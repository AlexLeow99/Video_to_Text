/* Browser-local video cache: streams /static/videos/<name>.mp4 into Cache
   Storage with progress and cancellation, records metadata in localStorage,
   paints every cache button, renders the "On this device" manager on the
   favorites page, and prepares the Service Worker offline shell. Nothing here
   uploads video bytes or asks the server to cache/transcode anything. */
(function () {
    'use strict';

    var CACHE_NAME = 'mikufans-media-v1';
    var SHELL_CACHE = 'mikufans-offline-shell-v10';
    var SHELL_URL = '/offline';
    var META_KEY = 'mikufans.videoCache.v1';
    var PROGRESS_KEY = 'mikufans.offlineProgress.v1';
    var LANG_KEY = 'mikufans.uiLang';
    var VIDEO_PREFIX = '/__mikufans_cache__/video/';
    var COVER_PREFIX = '/__mikufans_cache__/cover/';
    var DANMAKU_PREFIX = '/__mikufans_cache__/danmaku/';
    var SUBTITLE_PREFIX = '/__mikufans_cache__/subtitle/';
    var SW_TIMEOUT_MS = 8000;

    var hasCacheApi = typeof window.caches !== 'undefined'
        && typeof window.Response !== 'undefined'
        && typeof window.Headers !== 'undefined'
        && typeof window.ReadableStream !== 'undefined';

    var state = {
        supported: hasCacheApi && window.isSecureContext !== false,
        entries: [],
        map: new Map(),
        busy: new Map(),
        danmakuBusy: new Map(),
        swState: 'idle',
        swPromise: null,
        readyPromise: Promise.resolve()
    };
    var modal = null;
    var current = null;
    var confirming = null;

    // ------------------------------------------------------------ small helpers

    function txt(key, fallback) {
        return window.T ? window.T(key, fallback) : (fallback || key);
    }
    function fmt(key, params, fallback) {
        return window.TF ? window.TF(key, params, fallback) : txt(key, fallback);
    }
    function toast(message, isError) {
        if (window.showAppToast) {
            window.showAppToast(message, !!isError);
            return;
        }
        var host = document.querySelector('.toasts');
        if (!host) {
            host = document.createElement('div');
            host.className = 'toasts';
            document.body.appendChild(host);
        }
        var node = document.createElement('div');
        node.className = 'toast' + (isError ? ' error' : '');
        node.textContent = message;
        host.appendChild(node);
        window.setTimeout(function () { node.classList.add('hide'); }, 4500);
        window.setTimeout(function () { if (node.parentNode) node.parentNode.removeChild(node); }, 5200);
    }
    function el(tag, className, text) {
        var node = document.createElement(tag);
        if (className) node.className = className;
        if (text != null) node.textContent = text;
        return node;
    }
    function makeError(code, message, cause) {
        var err = new Error(message || code);
        err.code = code;
        if (cause) err.cause = cause;
        return err;
    }
    function normalizeError(err, signal) {
        if (err && err.code) return err;
        if ((signal && signal.aborted) || (err && err.name === 'AbortError')) {
            return makeError('canceled', 'Caching canceled', err);
        }
        if (err && (err.name === 'QuotaExceededError' || err.code === 22 || err.name === 'NS_ERROR_DOM_QUOTA_REACHED')) {
            return makeError('quota', 'Not enough browser storage', err);
        }
        if (err && err.name === 'TypeError') return makeError('network', 'Network error', err);
        return makeError('unknown', (err && err.message) || 'Cache failed', err);
    }
    function uiLang() {
        var lang = (document.documentElement.lang || 'en').toLowerCase();
        return lang.indexOf('zh') === 0 ? 'zh' : 'en';
    }
    function rememberLang() {
        try { window.localStorage.setItem(LANG_KEY, uiLang()); } catch (err) {}
    }
    function offlineUrl(filename) {
        return '/offline?video=' + encodeURIComponent(filename) + '&lang=' + encodeURIComponent(uiLang());
    }
    function videoKey(filename) {
        return new URL(VIDEO_PREFIX + encodeURIComponent(filename), window.location.origin).href;
    }
    function coverKey(filename) {
        return new URL(COVER_PREFIX + encodeURIComponent(filename), window.location.origin).href;
    }
    function danmakuKey(filename) {
        return new URL(DANMAKU_PREFIX + encodeURIComponent(filename), window.location.origin).href;
    }
    function subtitleKey(filename, lang) {
        return new URL(SUBTITLE_PREFIX + encodeURIComponent(filename) + '/' + encodeURIComponent(lang) + '.vtt', window.location.origin).href;
    }
    function subtitlePrefix(filename) {
        return new URL(SUBTITLE_PREFIX + encodeURIComponent(filename) + '/', window.location.origin).href;
    }
    function resolveSubtitleSrc(src) {
        if (typeof src !== 'string' || !src) return '';
        try {
            var url = new URL(src, window.location.origin);
            if (url.origin === window.location.origin
                && url.pathname.indexOf('/static/subtitles/') === 0
                && /\.vtt$/.test(url.pathname)) {
                return url.pathname;
            }
        } catch (err) {}
        return '';
    }
    function normalizeSubtitleList(value, keepSrc) {
        if (!Array.isArray(value)) return [];
        var seen = new Set();
        var out = [];
        value.forEach(function (item) {
            if (out.length >= 24 || !item || typeof item.lang !== 'string') return;
            var lang = item.lang.trim();
            if (!lang || seen.has(lang)) return;
            var label = typeof item.label === 'string' && item.label.trim() ? item.label.trim() : lang;
            var track = { lang: lang.slice(0, 64), label: label.slice(0, 120), default: item.default === true };
            var size = Number(item.size);
            if (isFinite(size) && size > 0) track.size = Math.floor(size);
            if (keepSrc && typeof item.src === 'string' && item.src) track.src = item.src;
            seen.add(track.lang);
            out.push(track);
        });
        return out;
    }
    function isWebVTTSource(text) {
        if (typeof text !== 'string' || !text || text.length > 2 * 1024 * 1024) return false;
        return text.replace(/^\uFEFF/, '').replace(/^\s+/, '').slice(0, 6) === 'WEBVTT';
    }
    function loadVideoSubtitles(filename) {
        return fetch('/api/videos/' + encodeURIComponent(filename) + '/subtitles', {
            headers: { 'Accept': 'application/json' },
            credentials: 'same-origin',
            cache: 'no-store'
        }).then(function (res) {
            if (!res.ok) throw new Error('subtitles ' + res.status);
            return res.json();
        });
    }
    async function deleteCachedSubtitles(cache, filename) {
        var prefix = subtitlePrefix(filename);
        try {
            var keys = await cache.keys();
            await Promise.all(keys.filter(function (req) {
                return req.url.indexOf(prefix) === 0;
            }).map(function (req) {
                return cache.delete(req).catch(function () {});
            }));
        } catch (err) {}
    }
    function shellKey() {
        return new URL(SHELL_URL, window.location.origin).href;
    }
    function bytesText(value) {
        var n = Number(value);
        if (!isFinite(n) || n < 0) return txt('library.cache_unknown_size');
        if (n === 0) return '0 B';
        var units = ['B', 'KB', 'MB', 'GB', 'TB'];
        var unit = 0;
        var size = n;
        while (size >= 1024 && unit < units.length - 1) {
            size /= 1024;
            unit += 1;
        }
        var digits = size >= 100 || unit === 0 ? 0 : 1;
        try {
            return size.toLocaleString(uiLang() === 'zh' ? 'zh-CN' : 'en-US', {
                maximumFractionDigits: digits,
                minimumFractionDigits: 0
            }) + ' ' + units[unit];
        } catch (err) {
            return size.toFixed(digits) + ' ' + units[unit];
        }
    }
    function entrySize(entry) {
        return entry && Number(entry.size) > 0 ? bytesText(entry.size) : txt('library.cache_unknown_size');
    }
    function formatDate(value) {
        var date = new Date(value);
        if (!value || isNaN(date.getTime())) return '';
        try {
            return date.toLocaleDateString(uiLang() === 'zh' ? 'zh-CN' : 'en-US', {
                year: 'numeric', month: 'short', day: 'numeric'
            });
        } catch (err) {
            return date.toISOString().slice(0, 10);
        }
    }
    function danmakuMetaText(entry) {
        if (!entry || !entry.danmakuUpdatedAt) return txt('library.cache_danmaku_missing');
        return fmt('library.cache_danmaku_meta', {
            count: Number(entry.danmakuCount) || 0,
            date: formatDate(entry.danmakuUpdatedAt) || txt('library.cached')
        });
    }
    function danmakuActionLabel(entry) {
        return entry && entry.danmakuUpdatedAt
            ? txt('library.cache_danmaku_update')
            : txt('library.cache_danmaku_download');
    }
    function subtitleMetaText(entry) {
        if (!entry || !Array.isArray(entry.subtitles) || !entry.subtitles.length) return '';
        var labels = entry.subtitles.map(function (track) {
            if (!track) return '';
            if (track.default || track.lang === 'def') return txt('player.subtitle_default', 'Default');
            return track.label || track.lang || '';
        }).filter(Boolean);
        if (!labels.length) return '';
        return fmt('library.cache_subtitles_meta', { tracks: labels.join(' · ') });
    }
    function buildCacheSubtitleNote(entry) {
        var text = subtitleMetaText(entry);
        if (!text) return null;
        var note = el('p', 'cache-subtitle-note muted', text);
        note.setAttribute('data-cache-subtitles', entry.filename);
        return note;
    }

    // ------------------------------------------------------------ offline playback progress

    // The offline shell (static/offline.html) writes this shared record; the
    // cache manager only reads it, plus deletes the matching entry when its
    // cache is removed. Keep the key and shape in sync with the offline player:
    // {"version":1,"entries":{"<filename>":{"time":<s>,"duration":<s>,"updatedAt":"<iso>"}}}
    function readProgressEntries() {
        try {
            var raw = window.localStorage.getItem(PROGRESS_KEY);
            if (!raw) return null;
            var parsed = JSON.parse(raw);
            if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
            if (parsed.version != null && parsed.version !== 1) return null;
            var entries = parsed.entries;
            if (!entries || typeof entries !== 'object' || Array.isArray(entries)) return null;
            return entries;
        } catch (err) {
            return null;
        }
    }
    function formatClock(value) {
        var total = Number(value);
        if (!isFinite(total) || total < 0) total = 0;
        total = Math.floor(total);
        var hours = Math.floor(total / 3600);
        var minutes = Math.floor((total % 3600) / 60);
        var seconds = total % 60;
        var ss = seconds < 10 ? '0' + seconds : String(seconds);
        if (hours > 0) {
            var mm = minutes < 10 ? '0' + minutes : String(minutes);
            return hours + ':' + mm + ':' + ss;
        }
        return minutes + ':' + ss;
    }
    // Returns null unless the stored entry is usable for display. Finished
    // takes precedence over resumable; a playhead under 2s that has not
    // finished shows nothing (the row keeps the plain "Play offline" action).
    function progressState(filename) {
        if (!filename) return null;
        var entries = readProgressEntries();
        if (!entries || !Object.prototype.hasOwnProperty.call(entries, filename)) return null;
        var item = entries[filename];
        if (!item || typeof item !== 'object' || Array.isArray(item)) return null;
        var time = item.time;
        var duration = item.duration;
        if (typeof time !== 'number' || typeof duration !== 'number') return null;
        if (!isFinite(time) || !isFinite(duration) || time < 0 || duration <= 0) return null;
        var finished = time >= duration - 2 || time >= duration * 0.98;
        var resumable = !finished && time >= 2 && (duration - time) > 2;
        if (!finished && !resumable) return null;
        var percent = Math.round((time / duration) * 100);
        if (percent < 0) percent = 0;
        if (percent > 100) percent = 100;
        return {
            finished: finished,
            percent: percent,
            time: time,
            duration: duration,
            timeText: formatClock(time),
            durationText: formatClock(duration)
        };
    }
    function progressText(progress) {
        return progress.finished
            ? txt('library.cache_finished')
            : fmt('library.cache_progress_meta', { time: progress.timeText, duration: progress.durationText });
    }
    // Best-effort cleanup: a missing/malformed record or a failed localStorage
    // write must never block removing the cache itself.
    function clearProgressEntry(filename) {
        if (!filename) return false;
        try {
            var raw = window.localStorage.getItem(PROGRESS_KEY);
            if (!raw) return false;
            var parsed = JSON.parse(raw);
            if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return false;
            if (parsed.version != null && parsed.version !== 1) return false;
            var entries = parsed.entries;
            if (!entries || typeof entries !== 'object' || Array.isArray(entries)) return false;
            if (!Object.prototype.hasOwnProperty.call(entries, filename)) return false;
            delete entries[filename];
            window.localStorage.setItem(PROGRESS_KEY, JSON.stringify({ version: 1, entries: entries }));
            return true;
        } catch (err) {
            return false;
        }
    }

    // ------------------------------------------------------------ metadata + keys

    function readMeta() {
        var list = [];
        try {
            var raw = window.localStorage.getItem(META_KEY);
            if (!raw) return [];
            var parsed = JSON.parse(raw);
            list = Array.isArray(parsed) ? parsed : (parsed && Array.isArray(parsed.entries) ? parsed.entries : []);
        } catch (err) {
            return [];
        }
        var seen = new Set();
        var out = [];
        list.forEach(function (item) {
            if (!item || typeof item.filename !== 'string' || !item.filename || seen.has(item.filename)) return;
            seen.add(item.filename);
            var entry = {
                filename: item.filename,
                title: typeof item.title === 'string' && item.title ? item.title : item.filename,
                size: Number(item.size) > 0 ? Number(item.size) : 0,
                cachedAt: typeof item.cachedAt === 'string' && item.cachedAt ? item.cachedAt : new Date().toISOString()
            };
            if (typeof item.quality === 'string' && item.quality) entry.quality = item.quality.slice(0, 24);
            if (typeof item.danmakuUpdatedAt === 'string' && item.danmakuUpdatedAt) {
                entry.danmakuUpdatedAt = item.danmakuUpdatedAt;
                var count = Number(item.danmakuCount);
                entry.danmakuCount = isFinite(count) && count > 0 ? Math.floor(count) : 0;
            }
            var subtitles = normalizeSubtitleList(item.subtitles, false);
            if (subtitles.length) entry.subtitles = subtitles;
            out.push(entry);
        });
        return out;
    }
    function saveMeta(entries) {
        try {
            window.localStorage.setItem(META_KEY, JSON.stringify({ version: 1, entries: entries }));
            return true;
        } catch (err) {
            return false;
        }
    }
    function rebuildMap() {
        state.map = new Map();
        state.entries.forEach(function (entry) { state.map.set(entry.filename, entry); });
    }

    // ------------------------------------------------------------ button painting

    function cacheButtons(filename) {
        var all = Array.prototype.slice.call(document.querySelectorAll('[data-cache-filename]'));
        if (!filename) return all;
        return all.filter(function (btn) { return btn.getAttribute('data-cache-filename') === filename; });
    }
    function paintCacheButton(btn) {
        var filename = btn.getAttribute('data-cache-filename');
        if (!filename) return;
        var entry = state.map.get(filename);
        var busy = state.busy.get(filename);
        var title = btn.getAttribute('data-cache-title') || filename;
        var label = btn.querySelector('[data-cache-label]');
        var aria;

        btn.classList.toggle('is-cached', !!entry);
        btn.classList.toggle('is-caching', !!busy && !entry);
        btn.removeAttribute('aria-busy');
        if (entry) {
            if (label) label.textContent = txt('library.cached');
            aria = fmt('library.cached_aria', { title: title });
        } else if (busy) {
            btn.setAttribute('aria-busy', 'true');
            if (label) {
                label.textContent = busy.percent == null
                    ? txt('library.caching')
                    : fmt('library.caching_pct', { percent: busy.percent });
            }
            aria = fmt('library.caching_aria', { title: title });
        } else {
            if (label) label.textContent = txt('library.cache');
            aria = fmt('library.cache_video_aria', { title: title });
        }
        btn.setAttribute('aria-label', aria);
        if (!label) btn.setAttribute('title', aria);
    }
    function paintCacheButtons(filename) {
        cacheButtons(filename).forEach(paintCacheButton);
    }
    function paintAllCacheButtons() {
        paintCacheButtons(null);
    }

    // ------------------------------------------------------------ cache storage

    function cacheContains(filename) {
        if (!state.supported) return Promise.resolve(false);
        return caches.open(CACHE_NAME).then(function (cache) {
            return cache.match(videoKey(filename));
        }).then(function (res) {
            return !!res;
        }).catch(function () {
            return state.map.has(filename);
        });
    }

    function reconcileEntries() {
        if (!state.supported) {
            state.entries = [];
            rebuildMap();
            return Promise.resolve();
        }
        return caches.open(CACHE_NAME).then(function (cache) {
            var meta = readMeta();
            var checks = meta.map(function (entry) {
                return cache.match(videoKey(entry.filename)).then(function (res) {
                    return res ? entry : null;
                }, function () {
                    return entry;
                });
            });
        return Promise.all(checks).then(function (results) {
            var kept = results.filter(Boolean);
            // A preserved metadata record may claim a danmaku snapshot that
            // is no longer in Cache Storage (e.g. a partial browser cleanup).
            // Drop the stale claim so the UI offers "Download danmaku".
            return Promise.all(kept.map(function (entry) {
                var pending = entry;
                if (entry.danmakuUpdatedAt) {
                    pending = cache.match(danmakuKey(entry.filename)).then(function (res) {
                        if (res) return entry;
                        var copy = Object.assign({}, entry);
                        delete copy.danmakuUpdatedAt;
                        delete copy.danmakuCount;
                        return copy;
                    }, function () { return entry; });
                }
                return Promise.resolve(pending).then(function (current) {
                    if (!current.subtitles || !current.subtitles.length) return current;
                    return Promise.all(current.subtitles.map(function (track) {
                        return cache.match(subtitleKey(current.filename, track.lang)).then(function (res) {
                            return res ? track : null;
                        }, function () { return track; });
                    })).then(function (tracks) {
                        var keptTracks = tracks.filter(Boolean);
                        if (keptTracks.length === current.subtitles.length) return current;
                        var copy = Object.assign({}, current);
                        if (keptTracks.length) copy.subtitles = keptTracks; else delete copy.subtitles;
                        return copy;
                    });
                });
            })).then(function (reconciled) {
                state.entries = reconciled;
                rebuildMap();
                if (reconciled.length !== meta.length || reconciled.some(function (entry, i) { return entry !== kept[i]; })) {
                    saveMeta(reconciled);
                }
                return cache.keys().then(function (requests) {
                    var known = new Set(reconciled.map(function (entry) { return entry.filename; }));
                    var removals = [];
                    requests.forEach(function (req) {
                        var pathname = new URL(req.url).pathname;
                        var encoded;
                        var filename;
                        if (pathname.indexOf(VIDEO_PREFIX) === 0) {
                            encoded = pathname.slice(VIDEO_PREFIX.length);
                            try { filename = decodeURIComponent(encoded); } catch (err) { filename = encoded; }
                            if (!known.has(filename)) {
                                removals.push(req);
                                removals.push(coverKey(filename));
                                removals.push(danmakuKey(filename));
                            }
                        } else if (pathname.indexOf(COVER_PREFIX) === 0) {
                            encoded = pathname.slice(COVER_PREFIX.length);
                            try { filename = decodeURIComponent(encoded); } catch (err) { filename = encoded; }
                            if (!known.has(filename)) removals.push(req);
                        } else if (pathname.indexOf(DANMAKU_PREFIX) === 0) {
                            encoded = pathname.slice(DANMAKU_PREFIX.length);
                            try { filename = decodeURIComponent(encoded); } catch (err) { filename = encoded; }
                            if (!known.has(filename)) removals.push(req);
                        } else if (pathname.indexOf(SUBTITLE_PREFIX) === 0) {
                            var rest = pathname.slice(SUBTITLE_PREFIX.length);
                            var slash = rest.indexOf('/');
                            encoded = slash >= 0 ? rest.slice(0, slash) : rest;
                            try { filename = decodeURIComponent(encoded); } catch (err) { filename = encoded; }
                            if (!known.has(filename)) removals.push(req);
                        }
                    });
                    return Promise.all(removals.map(function (key) {
                        return cache.delete(key).catch(function () {});
                    }));
                });
            });
        });
        }).catch(function (err) {
            if (window.console && console.warn) console.warn('cache reconcile failed', err);
            state.entries = readMeta();
            rebuildMap();
        });
    }

    // ------------------------------------------------------------ offline shell

    function ensureOfflineShell() {
        if (state.swPromise) return state.swPromise;
        if (!('serviceWorker' in navigator) || window.isSecureContext === false) {
            state.swState = 'unsupported';
            state.swPromise = Promise.resolve(false);
            return state.swPromise;
        }
        state.swState = 'pending';
        state.swPromise = (async function () {
            try {
                await navigator.serviceWorker.register('/sw.js', { scope: '/' });
                await Promise.race([
                    navigator.serviceWorker.ready,
                    new Promise(function (resolve, reject) {
                        window.setTimeout(function () { reject(new Error('Offline page preparation timed out')); }, SW_TIMEOUT_MS);
                    })
                ]);
                var cache = await caches.open(SHELL_CACHE);
                var cached = await cache.match(shellKey());
                if (!cached) {
                    var res = await fetch(shellKey(), { cache: 'no-store' });
                    if (!res.ok) throw new Error('Offline page HTTP ' + res.status);
                    await cache.put(shellKey(), res.clone());
                }
                state.swState = 'ready';
                return true;
            } catch (err) {
                if (window.console && console.warn) console.warn('offline shell unavailable', err);
                state.swState = 'failed';
                return false;
            }
        })();
        state.swPromise.then(function () {
            updateOpenDialogNote();
        });
        return state.swPromise;
    }

    function swNoteState() {
        if (!('serviceWorker' in navigator) || window.isSecureContext === false) return 'unsupported';
        return state.swState;
    }
    function applyOfflineNote(note) {
        if (!note) return;
        var sw = swNoteState();
        if (sw === 'ready') {
            note.className = 'cache-offline-note is-ready';
            note.textContent = txt('library.cache_offline_ready');
        } else if (sw === 'pending' || sw === 'idle') {
            note.className = 'cache-offline-note';
            note.textContent = txt('library.cache_offline_pending');
        } else {
            note.className = 'cache-offline-note is-warning';
            note.textContent = txt('library.cache_offline_warn');
        }
    }
    function updateOpenDialogNote() {
        if (!current || !modal) return;
        if (current.phase !== 'done' && current.phase !== 'exists') return;
        applyOfflineNote(modal.bodyEl.querySelector('#cacheOfflineNote'));
    }

    // ------------------------------------------------------------ download

    function resolveVideoSrc(filename, src) {
        var fallback = '/static/videos/' + encodeURIComponent(filename) + '.mp4';
        if (typeof src !== 'string' || !src) return fallback;
        try {
            var url = new URL(src, window.location.origin);
            if (url.origin === window.location.origin
                && url.pathname.indexOf('/static/videos/') === 0
                && /\.mp4$/.test(url.pathname)) {
                return url.pathname + url.search;
            }
        } catch (err) {}
        return fallback;
    }

    function cacheVideo(filename, title, options) {
        options = options || {};
        if (!filename) return Promise.reject(makeError('invalid', 'Missing filename'));
        if (!state.supported) return Promise.reject(makeError('unsupported', txt('library.cache_unsupported')));
        if (state.busy.has(filename)) return state.busy.get(filename).promise;

        var controller = options.controller || (typeof AbortController !== 'undefined' ? new AbortController() : null);
        var signal = controller ? controller.signal : undefined;
        var titleText = title || filename;
        var src = resolveVideoSrc(filename, options.src);
        var quality = typeof options.quality === 'string' ? options.quality.slice(0, 24) : '';
        var busyInfo = { controller: controller, promise: null, loaded: 0, total: 0, percent: null };
        state.busy.set(filename, busyInfo);
        paintCacheButtons(filename);

        var lastPainted = 0;
        var lastPercent = -1;
        function emitProgress(loaded, total, force) {
            var now = Date.now();
            var percent = total > 0 ? Math.min(100, Math.floor(loaded * 100 / total)) : null;
            if (!force && now - lastPainted < 80 && percent === lastPercent) return;
            lastPainted = now;
            lastPercent = percent;
            busyInfo.loaded = loaded;
            busyInfo.total = total;
            busyInfo.percent = percent;
            paintCacheButtons(filename);
            document.dispatchEvent(new CustomEvent('cache:progress', {
                detail: { filename: filename, loaded: loaded, total: total, percent: percent }
            }));
        }

        var task = (async function () {
            var key = videoKey(filename);
            var cover = coverKey(filename);
            var danmaku = danmakuKey(filename);
            var danmakuSnapshot = null;
            var cache = null;
            var reader = null;
            try {
                ensureOfflineShell();
                cache = await caches.open(CACHE_NAME);
                var existing = await cache.match(key);
                if (existing) {
                    var existingEntry = state.map.get(filename);
                    if (existingEntry) {
                        return { filename: filename, entry: existingEntry, alreadyCached: true, offlineReady: state.swState === 'ready' };
                    }
                    await cache.delete(key);
                    await cache.delete(cover);
                    await cache.delete(danmaku);
                    await deleteCachedSubtitles(cache, filename);
                }
                // Download the danmaku snapshot first, then the video. A
                // danmaku failure never blocks offline video playback; the
                // user can retry it later with the manual update action.
                try {
                    var dmResp = await fetch('/api/danmaku/' + encodeURIComponent(filename), {
                        method: 'GET',
                        cache: 'no-store',
                        credentials: 'same-origin',
                        signal: signal
                    });
                    if (!dmResp.ok) throw makeError('http', 'HTTP ' + dmResp.status);
                    var dmItems = await dmResp.json();
                    if (!Array.isArray(dmItems)) throw makeError('invalid', 'Invalid danmaku response');
                    var dmHeaders = new Headers();
                    dmHeaders.set('Content-Type', 'application/json; charset=utf-8');
                    await cache.put(new Request(danmaku), new Response(JSON.stringify(dmItems), { status: 200, statusText: 'OK', headers: dmHeaders }));
                    danmakuSnapshot = { count: dmItems.length, updatedAt: new Date().toISOString() };
                } catch (dmErr) {
                    if ((dmErr && dmErr.name === 'AbortError') || (signal && signal.aborted)) {
                        throw makeError('canceled', 'Canceled');
                    }
                }
                var resp = await fetch(src, {
                    method: 'GET',
                    cache: 'no-store',
                    credentials: 'same-origin',
                    signal: signal
                });
                if (!resp.ok) throw makeError('http', 'HTTP ' + resp.status);
                var contentType = (resp.headers.get('Content-Type') || '').toLowerCase();
                if (resp.status !== 200 || (contentType && contentType.indexOf('video/') !== 0) || !resp.body) {
                    throw makeError('invalid', 'Unexpected video response');
                }
                var total = Number(resp.headers.get('Content-Length')) || 0;
                if (total > 0 && navigator.storage && navigator.storage.estimate) {
                    try {
                        var estimate = await navigator.storage.estimate();
                        var available = (Number(estimate.quota) || 0) - (Number(estimate.usage) || 0);
                        if (available > 0 && total > available) {
                            try { await resp.body.cancel(); } catch (err) {}
                            throw makeError('quota', 'Not enough browser storage');
                        }
                    } catch (estimateErr) {
                        if (estimateErr && estimateErr.code === 'quota') throw estimateErr;
                    }
                }
                emitProgress(0, total, true);
                reader = resp.body.getReader();
                var loaded = 0;
                var stream = new ReadableStream({
                    pull: async function (streamController) {
                        try {
                            var chunk = await reader.read();
                            if (chunk.done) {
                                streamController.close();
                                return;
                            }
                            loaded += chunk.value.byteLength;
                            emitProgress(loaded, total, false);
                            streamController.enqueue(chunk.value);
                        } catch (readErr) {
                            streamController.error(readErr);
                        }
                    },
                    cancel: function (reason) {
                        try { reader.cancel(reason); } catch (err) {}
                    }
                });
                var headers = new Headers();
                headers.set('Content-Type', contentType || 'video/mp4');
                await cache.put(new Request(key), new Response(stream, { status: 200, statusText: 'OK', headers: headers }));
                emitProgress(loaded, total, true);
                if (signal && signal.aborted) throw makeError('canceled', 'Canceled');

                // The cover is optional; a failure here must not discard a
                // successfully cached video.
                try {
                    var coverResp = await fetch('/cover/' + encodeURIComponent(filename), {
                        cache: 'no-store',
                        credentials: 'same-origin',
                        signal: signal
                    });
                    if (coverResp.ok) {
                        var coverBlob = await coverResp.blob();
                        if (coverBlob.size > 0 && coverBlob.size <= 8 * 1024 * 1024) {
                            var coverHeaders = new Headers();
                            coverHeaders.set('Content-Type', coverResp.headers.get('Content-Type') || 'image/png');
                            await cache.put(new Request(cover), new Response(coverBlob, { status: 200, headers: coverHeaders }));
                        }
                    }
                } catch (coverErr) {
                    if (coverErr && coverErr.name === 'AbortError') throw coverErr;
                }
                if (signal && signal.aborted) throw makeError('canceled', 'Canceled');

                // Subtitle tracks are optional, like danmaku: a missing API or
                // track never fails the video cache. Only tracks that really
                // exist and pass the WEBVTT sanity check are saved.
                var cachedSubtitleTracks = [];
                try {
                    var subtitleData = await loadVideoSubtitles(filename);
                    if (subtitleData && subtitleData.enabled !== false) {
                        var apiTracks = normalizeSubtitleList(subtitleData.tracks, true);
                        for (var ti = 0; ti < apiTracks.length; ti++) {
                            var track = apiTracks[ti];
                            var trackSrc = resolveSubtitleSrc(track.src);
                            if (!trackSrc) continue;
                            if (signal && signal.aborted) throw makeError('canceled', 'Canceled');
                            try {
                                var trackResp = await fetch(trackSrc, {
                                    cache: 'no-store',
                                    credentials: 'same-origin',
                                    signal: signal
                                });
                                if (!trackResp.ok) continue;
                                var trackText = await trackResp.text();
                                if (!isWebVTTSource(trackText)) continue;
                                var trackKey = subtitleKey(filename, track.lang);
                                var trackHeaders = new Headers();
                                trackHeaders.set('Content-Type', 'text/vtt; charset=utf-8');
                                await cache.put(new Request(trackKey), new Response(trackText, { status: 200, statusText: 'OK', headers: trackHeaders }));
                                cachedSubtitleTracks.push({ lang: track.lang, label: track.label, default: track.default, size: trackText.length });
                            } catch (trackErr) {
                                if ((trackErr && trackErr.name === 'AbortError') || (signal && signal.aborted)) throw makeError('canceled', 'Canceled');
                            }
                        }
                    }
                } catch (subtitleErr) {
                    if ((subtitleErr && subtitleErr.code === 'canceled') || (subtitleErr && subtitleErr.name === 'AbortError') || (signal && signal.aborted)) throw makeError('canceled', 'Canceled');
                    if (window.console && console.warn) console.warn('cache subtitles failed', subtitleErr);
                }
                if (signal && signal.aborted) throw makeError('canceled', 'Canceled');

                var entry = { filename: filename, title: titleText, size: loaded, cachedAt: new Date().toISOString() };
                if (quality) entry.quality = quality;
                if (cachedSubtitleTracks.length) entry.subtitles = cachedSubtitleTracks;
                if (danmakuSnapshot) {
                    entry.danmakuCount = danmakuSnapshot.count;
                    entry.danmakuUpdatedAt = danmakuSnapshot.updatedAt;
                }
                if (!entry.size) {
                    try {
                        var stored = await cache.match(key);
                        if (stored) entry.size = (await stored.blob()).size;
                    } catch (err) {}
                }
                var next = [entry].concat(state.entries.filter(function (item) {
                    return item.filename !== filename;
                }));
                if (!saveMeta(next)) throw makeError('storage', 'Could not save cache metadata');
                state.entries = next;
                rebuildMap();
                if (navigator.storage && navigator.storage.persist) {
                    try { navigator.storage.persist().catch(function () {}); } catch (err) {}
                }
                paintAllCacheButtons();
                document.dispatchEvent(new CustomEvent('cache:change', {
                    detail: { filename: filename, entries: state.entries.slice() }
                }));
                return {
                    filename: filename,
                    entry: entry,
                    alreadyCached: false,
                    offlineReady: state.swState === 'ready'
                };
            } catch (err) {
                if (reader) { try { await reader.cancel(); } catch (cancelErr) {} }
                if (cache) {
                    try { await cache.delete(key); } catch (deleteErr) {}
                    try { await cache.delete(cover); } catch (deleteErr) {}
                    try { await cache.delete(danmaku); } catch (deleteErr) {}
                    try { await deleteCachedSubtitles(cache, filename); } catch (deleteErr) {}
                }
                throw normalizeError(err, signal);
            } finally {
                if (state.busy.get(filename) === busyInfo) state.busy.delete(filename);
                paintCacheButtons(filename);
            }
        })();
        busyInfo.promise = task;
        return task;
    }

    function removeVideo(filename) {
        if (!state.supported) return Promise.reject(makeError('unsupported', txt('library.cache_unsupported')));
        if (state.busy.has(filename)) return Promise.reject(makeError('busy', 'Caching in progress'));
        if (state.danmakuBusy.has(filename)) return Promise.reject(makeError('busy', 'Updating danmaku'));
        return caches.open(CACHE_NAME).then(function (cache) {
            return deleteCachedSubtitles(cache, filename).then(function () {
                return Promise.all([cache.delete(videoKey(filename)), cache.delete(coverKey(filename)), cache.delete(danmakuKey(filename))]);
            });
        }).then(function () {
            var next = state.entries.filter(function (entry) { return entry.filename !== filename; });
            if (!saveMeta(next)) throw makeError('storage', 'Could not save cache metadata');
            state.entries = next;
            rebuildMap();
            clearProgressEntry(filename);
            paintAllCacheButtons();
            document.dispatchEvent(new CustomEvent('cache:change', {
                detail: { filename: filename, entries: state.entries.slice() }
            }));
            return true;
        }).catch(function (err) {
            throw normalizeError(err, null);
        });
    }

    // Fetch the latest danmaku snapshot for an already cached video. The
    // manual update is intentionally explicit: no background polling touches
    // the offline snapshot while the user is just watching.
    function updateDanmaku(filename, options) {
        options = options || {};
        if (!filename) return Promise.reject(makeError('invalid', 'Missing filename'));
        if (!state.supported) return Promise.reject(makeError('unsupported', txt('library.cache_unsupported')));
        if (state.busy.has(filename)) return Promise.reject(makeError('busy', 'Caching in progress'));
        if (state.danmakuBusy.has(filename)) return state.danmakuBusy.get(filename);
        var task = (async function () {
            var cache = await caches.open(CACHE_NAME);
            var video = await cache.match(videoKey(filename));
            if (!video) throw makeError('missing', 'Cached video missing');
            var controller = options.controller || (typeof AbortController !== 'undefined' ? new AbortController() : null);
            var signal = controller ? controller.signal : undefined;
            var res;
            try {
                res = await fetch('/api/danmaku/' + encodeURIComponent(filename), {
                    method: 'GET',
                    cache: 'no-store',
                    credentials: 'same-origin',
                    signal: signal
                });
            } catch (err) {
                if ((err && err.name === 'AbortError') || (signal && signal.aborted)) throw makeError('canceled', 'Canceled');
                if (err && err.name === 'TypeError') throw makeError('network', 'Network error');
                throw makeError('unknown', (err && err.message) || 'Danmaku update failed');
            }
            if (!res.ok) throw makeError('http', 'HTTP ' + res.status);
            var items;
            try { items = await res.json(); } catch (err) { throw makeError('invalid', 'Invalid danmaku response'); }
            if (!Array.isArray(items)) throw makeError('invalid', 'Invalid danmaku response');
            var updatedAt = new Date().toISOString();
            var headers = new Headers();
            headers.set('Content-Type', 'application/json; charset=utf-8');
            await cache.put(new Request(danmakuKey(filename)), new Response(JSON.stringify(items), { status: 200, statusText: 'OK', headers: headers }));
            var next = state.entries.map(function (entry) {
                if (entry.filename !== filename) return entry;
                return Object.assign({}, entry, { danmakuCount: items.length, danmakuUpdatedAt: updatedAt });
            });
            if (!next.some(function (entry) { return entry.filename === filename; })) {
                next = readMeta().map(function (entry) {
                    if (entry.filename !== filename) return entry;
                    return Object.assign({}, entry, { danmakuCount: items.length, danmakuUpdatedAt: updatedAt });
                });
            }
            if (!next.some(function (entry) { return entry.filename === filename; })) {
                throw makeError('missing', 'Cached video metadata missing');
            }
            if (!saveMeta(next)) throw makeError('storage', 'Could not save cache metadata');
            state.entries = next;
            rebuildMap();
            paintAllCacheButtons();
            document.dispatchEvent(new CustomEvent('cache:change', {
                detail: { filename: filename, entries: state.entries.slice(), danmaku: true }
            }));
            return { filename: filename, count: items.length, updatedAt: updatedAt, entry: state.map.get(filename) };
        })();
        var tracked = task.then(function (result) {
            if (state.danmakuBusy.get(filename) === tracked) state.danmakuBusy.delete(filename);
            return result;
        }, function (err) {
            if (state.danmakuBusy.get(filename) === tracked) state.danmakuBusy.delete(filename);
            throw err;
        });
        state.danmakuBusy.set(filename, tracked);
        return tracked;
    }

    // ------------------------------------------------------------ manager (favorites page)

    function managerHost() {
        return document.getElementById('cacheManager');
    }
    function managerPresent() {
        return !!managerHost();
    }
    function managerRows() {
        var host = managerHost();
        return host ? Array.prototype.slice.call(host.querySelectorAll('[data-cache-entry]')) : [];
    }
    function findManagerRowButton(filename, attribute) {
        var rows = managerRows();
        for (var i = 0; i < rows.length; i++) {
            if (rows[i].getAttribute('data-cache-entry') === filename) {
                return rows[i].querySelector('[' + attribute + ']');
            }
        }
        return null;
    }
    function renderStorageFree() {
        var freeEl = document.getElementById('cacheStorageFree');
        if (!freeEl) return;
        if (!(navigator.storage && navigator.storage.estimate)) {
            freeEl.textContent = '';
            return;
        }
        navigator.storage.estimate().then(function (estimate) {
            if (!document.contains(freeEl)) return;
            var available = (Number(estimate.quota) || 0) - (Number(estimate.usage) || 0);
            freeEl.textContent = available > 0 ? fmt('library.cache_free', { size: bytesText(available) }) : '';
        }).catch(function () {
            freeEl.textContent = '';
        });
    }
    function makeButton(label, style, action, handler) {
        var btn = el('button', 'btn' + (style ? ' ' + style : ''), label);
        btn.type = 'button';
        if (action) btn.setAttribute('data-cache-action', action);
        if (handler) btn.addEventListener('click', handler);
        return btn;
    }
    function managerUpdateDanmaku(filename) {
        if (state.danmakuBusy.has(filename)) return;
        if (navigator.onLine === false) {
            toast(txt('library.cache_danmaku_offline'), true);
            return;
        }
        updateDanmaku(filename).then(function (result) {
            renderManager();
            toast(fmt('library.cache_danmaku_updated', { count: result.count }));
            var next = findManagerRowButton(filename, 'data-cache-danmaku');
            if (next) next.focus({ preventScroll: true });
        }).catch(function () {
            renderManager();
            toast(txt(navigator.onLine === false ? 'library.cache_danmaku_offline' : 'library.cache_danmaku_failed'), true);
            var next = findManagerRowButton(filename, 'data-cache-danmaku');
            if (next) next.focus({ preventScroll: true });
        });
    }
    function buildManagerRow(entry) {
        var row = el('article', 'cache-entry');
        row.setAttribute('data-cache-entry', entry.filename);

        var thumb = el('div', 'cache-entry-thumb');
        var img = document.createElement('img');
        img.src = '/cover/' + encodeURIComponent(entry.filename);
        img.alt = '';
        img.loading = 'lazy';
        img.addEventListener('error', function () { img.remove(); });
        thumb.appendChild(img);

        var main = el('div', 'cache-entry-main');
        var title = document.createElement('a');
        title.className = 'cache-entry-title';
        title.href = '/player/' + encodeURIComponent(entry.filename);
        title.textContent = entry.title || entry.filename;
        var meta = el('p', 'cache-entry-meta muted',
            fmt('library.cache_entry_meta', {
                size: entrySize(entry),
                date: formatDate(entry.cachedAt) || txt('library.cached')
            }));
        if (entry.quality) {
            meta.textContent = fmt('library.cache_quality_meta', { quality: entry.quality }) + ' · ' + meta.textContent;
        }
        main.appendChild(title);
        main.appendChild(meta);
        main.appendChild(el('p', 'cache-entry-meta cache-entry-danmaku muted', danmakuMetaText(entry)));

        var progress = progressState(entry.filename);
        if (progress) {
            var progressBox = el('div', 'cache-entry-progress');
            progressBox.setAttribute('data-cache-progress', entry.filename);
            var track = el('div', 'cache-progress-track');
            track.setAttribute('role', 'progressbar');
            track.setAttribute('aria-valuemin', '0');
            track.setAttribute('aria-valuemax', '100');
            track.setAttribute('aria-valuenow', String(progress.percent));
            track.setAttribute('aria-label', fmt('library.cache_progress_aria', { percent: progress.percent }));
            var fill = el('span', 'cache-progress-fill');
            fill.style.width = progress.percent + '%';
            track.appendChild(fill);
            progressBox.appendChild(track);
            progressBox.appendChild(el('span', 'cache-entry-progress-text muted', progressText(progress)));
            main.appendChild(progressBox);
        }

        var actions = el('div', 'cache-entry-actions');
        if (confirming === entry.filename) {
            var confirmBox = el('div', 'cache-entry-confirm');
            confirmBox.appendChild(el('span', 'cache-confirm-label', txt('library.cache_remove_title')));
            var cancel = makeButton(txt('library.cache_remove_keep'), 'ghost small', 'remove-cancel', function () {
                confirming = null;
                renderManager();
                var removeBtn = findManagerRowButton(entry.filename, 'data-cache-remove');
                if (removeBtn) removeBtn.focus();
            });
            cancel.setAttribute('data-cache-remove-cancel', entry.filename);
            var remove = makeButton(txt('library.cache_remove_confirm'), 'danger small', 'remove-confirm', function () {
                confirmManagerRemove(entry.filename);
            });
            remove.setAttribute('data-cache-remove-confirm', entry.filename);
            confirmBox.appendChild(cancel);
            confirmBox.appendChild(remove);
            actions.appendChild(confirmBox);
        } else {
            var updatingDanmaku = state.danmakuBusy.has(entry.filename);
            var danmakuBtn = makeButton(updatingDanmaku ? txt('library.cache_danmaku_updating') : danmakuActionLabel(entry), 'ghost small', 'update-danmaku', function () {
                managerUpdateDanmaku(entry.filename);
            });
            danmakuBtn.setAttribute('data-cache-danmaku', entry.filename);
            if (updatingDanmaku) danmakuBtn.disabled = true;
            actions.appendChild(danmakuBtn);
            var play = document.createElement('a');
            play.className = 'btn primary small';
            play.href = offlineUrl(entry.filename);
            play.setAttribute('data-cache-play', entry.filename);
            play.textContent = progress
                ? txt(progress.finished ? 'library.cache_replay' : 'library.cache_continue')
                : txt('library.cache_play_offline');
            var removeBtn = makeButton(txt('library.cache_remove'), 'ghost small', 'remove', function () {
                confirming = entry.filename;
                renderManager();
                // Land on the non-destructive choice first so a repeated
                // Enter/Space cannot remove the cache without reading.
                var cancelBtn = findManagerRowButton(entry.filename, 'data-cache-remove-cancel');
                if (cancelBtn) cancelBtn.focus();
            });
            removeBtn.setAttribute('data-cache-remove', entry.filename);
            actions.appendChild(play);
            actions.appendChild(removeBtn);
        }

        row.appendChild(thumb);
        row.appendChild(main);
        row.appendChild(actions);
        return row;
    }
    function confirmManagerRemove(filename) {
        var host = managerHost();
        if (!host) return;
        var rows = managerRows();
        var index = rows.findIndex(function (row) { return row.getAttribute('data-cache-entry') === filename; });
        var buttons = host.querySelectorAll('[data-cache-remove-confirm], [data-cache-remove-cancel]');
        Array.prototype.forEach.call(buttons, function (btn) {
            if (btn.getAttribute('data-cache-remove-confirm') === filename || btn.closest('.cache-entry-confirm')) {
                btn.disabled = true;
            }
        });
        removeVideo(filename).then(function () {
            confirming = null;
            toast(txt('library.cache_removed'));
            renderManager();
            var after = managerRows();
            var targetRow = after.length ? after[Math.min(index, after.length - 1)] : null;
            var target = targetRow ? targetRow.querySelector('[data-cache-play]') : null;
            if (!target) target = document.getElementById('localCacheHeading');
            if (target) target.focus();
        }).catch(function () {
            confirming = null;
            renderManager();
            toast(txt('library.cache_remove_failed'), true);
            var removeBtn = findManagerRowButton(filename, 'data-cache-remove');
            if (removeBtn) removeBtn.focus();
        });
    }
    function renderManager() {
        var host = managerHost();
        if (!host) return;
        host.setAttribute('aria-busy', 'false');
        host.textContent = '';
        var summary = document.getElementById('cacheManagerSummary');
        var entries = state.entries.slice();
        var total = 0;
        entries.forEach(function (entry) { total += Number(entry.size) || 0; });
        if (summary) {
            summary.textContent = state.supported
                ? fmt('library.cache_manager_summary', { count: entries.length, size: bytesText(total) })
                : '';
        }
        renderStorageFree();
        if (!state.supported) {
            var errorBox = el('div', 'cache-manager-empty');
            errorBox.appendChild(el('strong', '', txt('library.cache_unavailable_title')));
            errorBox.appendChild(el('p', 'muted', txt('library.cache_unsupported')));
            host.appendChild(errorBox);
            return;
        }
        if (!entries.length) {
            var empty = el('div', 'cache-manager-empty');
            empty.appendChild(el('span', 'cache-manager-empty-icon', '⇩'));
            empty.appendChild(el('strong', '', txt('library.cache_empty')));
            empty.appendChild(el('p', 'muted', txt('library.cache_empty_hint')));
            host.appendChild(empty);
            return;
        }
        var list = el('div', 'cache-entries');
        entries.forEach(function (entry) { list.appendChild(buildManagerRow(entry)); });
        host.appendChild(list);
    }

    // ------------------------------------------------------------ cache dialog

    function ensureModal() {
        if (modal) return modal;
        var root = el('div', 'cache-modal');
        root.id = 'cacheModal';
        root.hidden = true;
        root.innerHTML = '<div class="cache-modal-backdrop" data-cache-backdrop></div>'
            + '<section class="cache-dialog" role="dialog" aria-modal="true" aria-labelledby="cacheModalTitle" tabindex="-1">'
            + '<div class="cache-dialog-head">'
            + '<div class="cache-dialog-head-copy"><h2 id="cacheModalTitle"></h2><p class="cache-dialog-video" id="cacheModalVideo"></p></div>'
            + '<button class="cache-dialog-close" id="cacheModalClose" type="button">&times;</button>'
            + '</div>'
            + '<div class="cache-dialog-body" id="cacheModalBody"></div>'
            + '</section>';
        document.body.appendChild(root);
        modal = {
            root: root,
            dialog: root.querySelector('.cache-dialog'),
            titleEl: root.querySelector('#cacheModalTitle'),
            videoEl: root.querySelector('#cacheModalVideo'),
            bodyEl: root.querySelector('#cacheModalBody'),
            closeBtn: root.querySelector('#cacheModalClose')
        };
        root.querySelector('[data-cache-backdrop]').addEventListener('click', handleCloseAction);
        modal.closeBtn.addEventListener('click', handleCloseAction);
        root.addEventListener('keydown', onModalKeydown);
        return modal;
    }
    function onModalKeydown(event) {
        if (!current || !modal) return;
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            handleCloseAction();
            return;
        }
        if (event.key !== 'Tab') return;
        var focusables = Array.prototype.slice.call(modal.dialog.querySelectorAll(
            'button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
        )).filter(function (node) { return node.getClientRects().length > 0; });
        if (!focusables.length) {
            event.preventDefault();
            modal.dialog.focus();
            return;
        }
        var first = focusables[0];
        var last = focusables[focusables.length - 1];
        var active = document.activeElement;
        if (event.shiftKey) {
            if (active === first || !modal.dialog.contains(active)) {
                event.preventDefault();
                last.focus();
            }
        } else if (active === last || !modal.dialog.contains(active)) {
            event.preventDefault();
            first.focus();
        }
    }
    function focusDialog() {
        if (modal) modal.dialog.focus({ preventScroll: true });
    }
    function setDialogHeader(title, filename, titleText) {
        modal.titleEl.textContent = title;
        modal.videoEl.textContent = titleText || filename;
    }
    function updateDialogCloseLabel(phase) {
        if (!modal) return;
        var label;
        if (phase === 'preparing' || phase === 'downloading') label = txt('library.cache_cancel');
        else if (phase === 'canceling') label = txt('library.cache_closing');
        else label = txt('library.cache_close');
        modal.closeBtn.setAttribute('aria-label', label);
    }
    function closeModal(restoreFocus) {
        if (!modal || modal.root.hidden) {
            current = null;
            return;
        }
        var trigger = current && current.trigger;
        modal.root.hidden = true;
        modal.bodyEl.textContent = '';
        document.body.classList.remove('cache-modal-open');
        current = null;
        if (restoreFocus !== false) {
            if (trigger && document.contains(trigger) && trigger.getClientRects().length) {
                trigger.focus({ preventScroll: true });
            } else {
                var fallback = document.getElementById('localCacheHeading')
                    || document.getElementById('favoritesHeading')
                    || document.querySelector('#navUser:not([hidden]) .avatar-trigger');
                if (fallback) fallback.focus({ preventScroll: true });
            }
        }
    }
    function handleCloseAction() {
        if (!current) return;
        if (current.phase === 'canceling') return;
        if (current.phase === 'checking' || current.phase === 'choose' || current.phase === 'exists' || current.phase === 'done'
            || current.phase === 'error' || current.phase === 'confirm-remove' || current.phase === 'unsupported') {
            closeModal(true);
            return;
        }
        if (current.phase === 'preparing' || current.phase === 'downloading') requestCancel();
    }

    function updateProgressDOM(ctx, progress) {
        if (!modal) return;
        var status = modal.bodyEl.querySelector('#cacheProgressStatus');
        var percent = modal.bodyEl.querySelector('#cacheProgressPercent');
        var bar = modal.bodyEl.querySelector('#cacheProgressBar');
        var fill = modal.bodyEl.querySelector('#cacheProgressFill');
        var bytes = modal.bodyEl.querySelector('#cacheProgressBytes');
        var cancel = modal.bodyEl.querySelector('[data-cache-action="cancel"]');
        if (!bar || !fill) return;
        progress = progress || { loaded: 0, total: 0, percent: null };
        var canceling = ctx.phase === 'canceling';
        var preparing = ctx.phase === 'checking' || ctx.phase === 'preparing';
        if (status) {
            status.textContent = canceling ? txt('library.cache_closing')
                : preparing ? txt('library.cache_preparing') : txt('library.caching');
        }
        if (percent) percent.textContent = progress.percent == null ? '' : progress.percent + '%';
        bar.classList.toggle('is-indeterminate', progress.percent == null);
        if (progress.percent == null) {
            bar.removeAttribute('aria-valuenow');
            bar.setAttribute('aria-valuetext', progress.loaded > 0 ? bytesText(progress.loaded) : txt('library.cache_preparing'));
            fill.style.width = '';
        } else {
            bar.setAttribute('aria-valuenow', String(progress.percent));
            bar.setAttribute('aria-valuetext', progress.percent + '%');
            fill.style.width = progress.percent + '%';
        }
        if (bytes) {
            if (progress.total > 0) bytes.textContent = bytesText(progress.loaded) + ' / ' + bytesText(progress.total);
            else if (progress.loaded > 0) bytes.textContent = bytesText(progress.loaded);
            else bytes.textContent = '';
        }
        if (cancel) {
            cancel.disabled = canceling;
            cancel.textContent = canceling ? txt('library.cache_closing') : txt('library.cache_cancel');
        }
    }

    function renderProgressState(ctx) {
        if (!modal) return;
        setDialogHeader(txt('library.cache_title'), ctx.filename, ctx.title);
        updateDialogCloseLabel(ctx.phase);
        modal.bodyEl.textContent = '';
        var wrap = el('div', 'cache-progress-view');
        var head = el('div', 'cache-progress-head');
        var status = el('strong', 'cache-progress-status');
        status.id = 'cacheProgressStatus';
        var percent = el('span', 'cache-progress-percent');
        percent.id = 'cacheProgressPercent';
        head.appendChild(status);
        head.appendChild(percent);
        var bar = el('div', 'cache-progress');
        bar.id = 'cacheProgressBar';
        bar.setAttribute('role', 'progressbar');
        bar.setAttribute('aria-valuemin', '0');
        bar.setAttribute('aria-valuemax', '100');
        bar.setAttribute('aria-label', txt('library.cache_progress_label'));
        var fill = el('span', 'cache-progress-fill');
        fill.id = 'cacheProgressFill';
        bar.appendChild(fill);
        var bytes = el('p', 'cache-progress-bytes');
        bytes.id = 'cacheProgressBytes';
        wrap.appendChild(head);
        wrap.appendChild(bar);
        wrap.appendChild(bytes);
        if (ctx.quality) {
            var qualityNote = el('p', 'cache-quality-note cache-quality-progress muted',
                fmt('library.cache_quality_meta', { quality: ctx.quality }));
            wrap.appendChild(qualityNote);
        }
        wrap.appendChild(el('p', 'cache-muted-note', txt('library.cache_desc')));
        if (ctx.phase !== 'checking') {
            var actions = el('div', 'cache-dialog-actions');
            var cancel = makeButton(
                ctx.phase === 'canceling' ? txt('library.cache_closing') : txt('library.cache_cancel'),
                'ghost', 'cancel', requestCancel
            );
            if (ctx.phase === 'canceling') cancel.disabled = true;
            actions.appendChild(cancel);
            wrap.appendChild(actions);
        }
        modal.bodyEl.appendChild(wrap);
        updateProgressDOM(ctx, ctx.progress || { loaded: 0, total: 0, percent: null });
    }

    function buildCacheDanmakuBlock(ctx) {
        var entry = ctx.entry || state.map.get(ctx.filename) || {};
        var block = el('div', 'cache-danmaku-block');
        block.id = 'cacheDialogDanmaku';
        block.appendChild(el('p', 'cache-danmaku-status muted', danmakuMetaText(entry)));
        var updating = state.danmakuBusy.has(ctx.filename);
        var button = makeButton(updating ? txt('library.cache_danmaku_updating') : danmakuActionLabel(entry), 'ghost small', 'update-danmaku', function () {
            dialogUpdateDanmaku(ctx, button);
        });
        button.setAttribute('data-cache-danmaku', ctx.filename);
        button.setAttribute('data-cache-danmaku-dialog', ctx.filename);
        if (updating) button.disabled = true;
        block.appendChild(button);
        return block;
    }
    function refreshDialogDanmakuBlock(ctx) {
        if (!modal) return;
        var old = modal.bodyEl.querySelector('#cacheDialogDanmaku');
        if (old) old.replaceWith(buildCacheDanmakuBlock(ctx));
    }
    function dialogUpdateDanmaku(ctx, button) {
        if (!ctx || state.danmakuBusy.has(ctx.filename)) return;
        if (navigator.onLine === false) {
            toast(txt('library.cache_danmaku_offline'), true);
            return;
        }
        if (button) {
            button.disabled = true;
            button.textContent = txt('library.cache_danmaku_updating');
        }
        updateDanmaku(ctx.filename).then(function (result) {
            ctx.entry = result.entry || state.map.get(ctx.filename) || ctx.entry;
            refreshDialogDanmakuBlock(ctx);
            toast(fmt('library.cache_danmaku_updated', { count: result.count }));
            var next = modal && modal.bodyEl.querySelector('#cacheDialogDanmaku [data-cache-danmaku]');
            if (next) next.focus({ preventScroll: true });
        }).catch(function () {
            if (button && button.isConnected) {
                button.disabled = false;
                button.textContent = danmakuActionLabel(ctx.entry || state.map.get(ctx.filename));
            }
            toast(txt(navigator.onLine === false ? 'library.cache_danmaku_offline' : 'library.cache_danmaku_failed'), true);
        });
    }

    function renderDone(ctx) {
        if (!modal) return;
        setDialogHeader(txt('library.cache_done_title'), ctx.filename, ctx.title);
        updateDialogCloseLabel('done');
        modal.bodyEl.textContent = '';
        var entry = ctx.entry || state.map.get(ctx.filename) || { filename: ctx.filename, title: ctx.title, size: 0 };
        ctx.entry = entry;
        var result = el('div', 'cache-result');
        result.appendChild(el('span', 'cache-state-icon success', '✓'));
        result.appendChild(el('p', 'cache-result-desc', fmt('library.cache_done_desc', { size: entrySize(entry) })));
        if (entry.quality) {
            result.appendChild(el('p', 'cache-quality-note muted', fmt('library.cache_quality_meta', { quality: entry.quality })));
        }
        var subtitleNote = buildCacheSubtitleNote(entry);
        if (subtitleNote) result.appendChild(subtitleNote);
        result.appendChild(buildCacheDanmakuBlock(ctx));
        var note = el('p', 'cache-offline-note');
        note.id = 'cacheOfflineNote';
        result.appendChild(note);
        modal.bodyEl.appendChild(result);
        var actions = el('div', 'cache-dialog-actions');
        var play = document.createElement('a');
        play.className = 'btn primary';
        play.href = offlineUrl(ctx.filename);
        play.setAttribute('data-cache-action', 'offline-play');
        play.textContent = txt('library.cache_play_offline');
        actions.appendChild(play);
        actions.appendChild(makeButton(txt('library.cache_close'), 'ghost', 'close', function () { closeModal(true); }));
        modal.bodyEl.appendChild(actions);
        applyOfflineNote(note);
        focusDialog();
    }

    function renderExists(ctx) {
        if (!modal) return;
        ctx.phase = 'exists';
        ctx.entry = state.map.get(ctx.filename) || ctx.entry;
        setDialogHeader(txt('library.cache_exists_title'), ctx.filename, ctx.title);
        updateDialogCloseLabel('exists');
        modal.bodyEl.textContent = '';
        var result = el('div', 'cache-result');
        result.appendChild(el('span', 'cache-state-icon success', '✓'));
        result.appendChild(el('p', 'cache-result-desc', fmt('library.cache_exists_desc', {
            size: entrySize(ctx.entry)
        })));
        if (ctx.entry && ctx.entry.quality) {
            result.appendChild(el('p', 'cache-quality-note muted', fmt('library.cache_quality_meta', { quality: ctx.entry.quality })));
        }
        var subtitleNote = buildCacheSubtitleNote(ctx.entry);
        if (subtitleNote) result.appendChild(subtitleNote);
        result.appendChild(buildCacheDanmakuBlock(ctx));
        var note = el('p', 'cache-offline-note');
        note.id = 'cacheOfflineNote';
        result.appendChild(note);
        modal.bodyEl.appendChild(result);
        var actions = el('div', 'cache-dialog-actions');
        var play = document.createElement('a');
        play.className = 'btn primary';
        play.href = offlineUrl(ctx.filename);
        play.setAttribute('data-cache-action', 'offline-play');
        play.textContent = txt('library.cache_play_offline');
        actions.appendChild(play);
        actions.appendChild(makeButton(txt('library.cache_remove'), 'danger', 'remove', function () {
            ctx.phase = 'confirm-remove';
            renderConfirmRemove(ctx);
        }));
        actions.appendChild(makeButton(txt('library.cache_close'), 'ghost', 'close', function () { closeModal(true); }));
        modal.bodyEl.appendChild(actions);
        applyOfflineNote(note);
        focusDialog();
    }

    function renderConfirmRemove(ctx) {
        if (!modal) return;
        setDialogHeader(txt('library.cache_remove_title'), ctx.filename, ctx.title);
        updateDialogCloseLabel('confirm-remove');
        modal.bodyEl.textContent = '';
        modal.bodyEl.appendChild(el('p', 'cache-result-desc', txt('library.cache_remove_desc')));
        var actions = el('div', 'cache-dialog-actions');
        actions.appendChild(makeButton(txt('library.cache_remove_keep'), 'ghost', 'remove-keep', function () {
            renderExists(ctx);
        }));
        actions.appendChild(makeButton(txt('library.cache_remove_confirm'), 'danger', 'remove-confirm', function (event) {
            confirmModalRemove(ctx, event.currentTarget);
        }));
        modal.bodyEl.appendChild(actions);
        focusDialog();
    }

    function confirmModalRemove(ctx, button) {
        if (!ctx || ctx.removing) return;
        ctx.removing = true;
        Array.prototype.forEach.call(modal.bodyEl.querySelectorAll('button, a'), function (node) {
            if (node.tagName === 'BUTTON') node.disabled = true;
        });
        removeVideo(ctx.filename).then(function () {
            if (current !== ctx) return;
            closeModal(true);
            toast(txt('library.cache_removed'));
        }).catch(function () {
            if (current !== ctx) return;
            ctx.removing = false;
            renderExists(ctx);
            toast(txt('library.cache_remove_failed'), true);
        });
    }

    function errorMessage(key) {
        switch (key) {
            case 'quota': return txt('library.cache_quota');
            case 'network': return txt('library.cache_network');
            case 'http': return txt('library.cache_http_error');
            case 'invalid': return txt('library.cache_invalid');
            default: return txt('library.cache_failed');
        }
    }
    function renderError(ctx) {
        if (!modal) return;
        if (ctx.error && ctx.error.code === 'unsupported') {
            renderUnsupported(ctx);
            return;
        }
        setDialogHeader(txt('library.cache_failed_title'), ctx.filename, ctx.title);
        updateDialogCloseLabel('error');
        modal.bodyEl.textContent = '';
        var result = el('div', 'cache-result');
        result.appendChild(el('span', 'cache-state-icon error', '!'));
        result.appendChild(el('p', 'cache-result-desc', errorMessage(ctx.error && ctx.error.code)));
        modal.bodyEl.appendChild(result);
        var actions = el('div', 'cache-dialog-actions');
        actions.appendChild(makeButton(txt('library.cache_retry'), 'primary', 'retry', function () {
            startCaching(ctx);
        }));
        if (ctx.qualities && ctx.qualities.length > 1) {
            actions.appendChild(makeButton(txt('library.cache_change_quality'), 'ghost', 'change-quality', function () {
                renderChoose(ctx);
            }));
        }
        actions.appendChild(makeButton(txt('library.cache_close'), 'ghost', 'close', function () { closeModal(true); }));
        modal.bodyEl.appendChild(actions);
        focusDialog();
    }

    function renderUnsupported(ctx) {
        if (!modal) return;
        ctx.phase = 'unsupported';
        setDialogHeader(txt('library.cache_unavailable_title'), ctx.filename, ctx.title);
        updateDialogCloseLabel('unsupported');
        modal.bodyEl.textContent = '';
        var result = el('div', 'cache-result');
        result.appendChild(el('span', 'cache-state-icon error', '!'));
        result.appendChild(el('p', 'cache-result-desc', txt('library.cache_unsupported')));
        modal.bodyEl.appendChild(result);
        var actions = el('div', 'cache-dialog-actions');
        actions.appendChild(makeButton(txt('library.cache_close'), 'ghost', 'close', function () { closeModal(true); }));
        modal.bodyEl.appendChild(actions);
        focusDialog();
    }

    function loadVideoQualities(filename) {
        return fetch('/api/videos/' + encodeURIComponent(filename) + '/qualities', {
            headers: { 'Accept': 'application/json' },
            credentials: 'same-origin'
        }).then(function (res) {
            if (!res.ok) throw new Error('qualities ' + res.status);
            return res.json();
        });
    }

    function renderChoose(ctx) {
        if (!modal) return;
        ctx.phase = 'choose';
        setDialogHeader(txt('library.cache_choose_title'), ctx.filename, ctx.title);
        updateDialogCloseLabel('choose');
        modal.bodyEl.textContent = '';
        var wrap = el('div', 'cache-choose-view');
        wrap.appendChild(el('p', 'cache-choose-desc muted', txt('library.cache_choose_desc')));
        var options = el('div', 'cache-quality-options');
        options.setAttribute('role', 'radiogroup');
        options.setAttribute('aria-label', txt('library.cache_choose_title'));
        ctx.qualities.forEach(function (quality, index) {
            var label = el('label', 'cache-quality-option');
            var input = document.createElement('input');
            input.type = 'radio';
            input.name = 'cache-quality';
            input.value = String(index);
            input.checked = index === ctx.selectedQuality;
            var copy = el('span', 'cache-quality-option-text');
            var title = el('span', 'cache-quality-option-label', String(quality.label || ''));
            if (ctx.triggerQuality && quality.label === ctx.triggerQuality) {
                title.appendChild(el('span', 'cache-quality-current', txt('library.cache_current_quality')));
            }
            copy.appendChild(title);
            if (Number(quality.size) > 0) {
                copy.appendChild(el('span', 'cache-quality-option-size muted', bytesText(quality.size)));
            }
            label.appendChild(input);
            label.appendChild(copy);
            options.appendChild(label);
        });
        wrap.appendChild(options);
        var actions = el('div', 'cache-dialog-actions');
        actions.appendChild(makeButton(txt('library.cache_start'), 'primary', 'start', function () {
            var chosen = modal.bodyEl.querySelector('input[name="cache-quality"]:checked');
            var index = chosen ? Number(chosen.value) : ctx.selectedQuality;
            var quality = ctx.qualities[index] || ctx.qualities[0];
            if (!quality) return;
            ctx.selectedQuality = index;
            ctx.src = resolveVideoSrc(ctx.filename, quality.src);
            ctx.quality = String(quality.label || '');
            startCaching(ctx);
        }));
        actions.appendChild(makeButton(txt('library.cache_close'), 'ghost', 'close', function () { closeModal(true); }));
        wrap.appendChild(actions);
        modal.bodyEl.appendChild(wrap);
        var selected = modal.bodyEl.querySelector('input[name="cache-quality"]:checked');
        if (selected) selected.focus({ preventScroll: true });
        else focusDialog();
    }

    // Videos with several renditions ask which one to save. The player's
    // currently playing quality is preselected; the favorites page falls back
    // to the server default (1080P when present, otherwise the original).
    // Single-rendition videos continue to start downloading immediately.
    function chooseQualityOrStart(ctx) {
        var triggerQuality = ctx.quality;
        return loadVideoQualities(ctx.filename).then(function (data) {
            if (current !== ctx) return;
            var qualities = data && Array.isArray(data.qualities) ? data.qualities.filter(function (quality) {
                return quality && typeof quality.src === 'string' && quality.src;
            }) : [];
            if (qualities.length <= 1) {
                if (qualities.length === 1) {
                    ctx.src = resolveVideoSrc(ctx.filename, qualities[0].src);
                    ctx.quality = String(qualities[0].label || ctx.quality || '');
                } else if (!ctx.src) {
                    ctx.src = '/static/videos/' + encodeURIComponent(ctx.filename) + '.mp4';
                }
                startCaching(ctx);
                return;
            }
            ctx.triggerQuality = triggerQuality;
            ctx.qualities = qualities;
            var selected = -1;
            if (triggerQuality) {
                selected = qualities.findIndex(function (quality) { return quality.label === triggerQuality; });
            }
            if (selected < 0 && data.selected_src) {
                selected = qualities.findIndex(function (quality) { return quality.src === data.selected_src; });
            }
            if (selected < 0 && data.selected_label) {
                selected = qualities.findIndex(function (quality) { return quality.label === data.selected_label; });
            }
            if (selected < 0) {
                selected = qualities.findIndex(function (quality) { return quality.selected; });
            }
            if (selected < 0) selected = 0;
            ctx.selectedQuality = selected;
            renderChoose(ctx);
        }).catch(function (err) {
            if (window.console && console.warn) console.warn('cache quality options failed', err);
            if (current !== ctx) return;
            if (!ctx.src) {
                ctx.src = '/static/videos/' + encodeURIComponent(ctx.filename) + '.mp4';
            }
            startCaching(ctx);
        });
    }

    function attachTask(ctx, task) {
        task.then(function (result) {
            if (current !== ctx) return;
            ctx.cancelRequested = false;
            ctx.phase = 'done';
            ctx.entry = (result && result.entry) || state.map.get(ctx.filename) || {
                filename: ctx.filename, title: ctx.title, size: 0, cachedAt: new Date().toISOString()
            };
            renderDone(ctx);
        }, function (err) {
            if (current !== ctx) return;
            if (ctx.cancelRequested || (err && err.code === 'canceled')) {
                closeModal(true);
                toast(txt('library.cache_canceled'));
                return;
            }
            ctx.phase = 'error';
            ctx.error = err;
            renderError(ctx);
        });
    }

    function startCaching(ctx) {
        if (current !== ctx || !modal) return;
        ctx.phase = 'preparing';
        ctx.progress = null;
        ctx.error = null;
        ctx.cancelRequested = false;
        ctx.removing = false;
        ctx.controller = typeof AbortController !== 'undefined' ? new AbortController() : null;
        if (state.swState === 'idle') ensureOfflineShell();
        renderProgressState(ctx);
        focusDialog();
        var task = cacheVideo(ctx.filename, ctx.title, {
            controller: ctx.controller, src: ctx.src, quality: ctx.quality
        });
        ctx.task = task;
        attachTask(ctx, task);
    }

    function requestCancel() {
        if (!current) return;
        if (current.phase !== 'preparing' && current.phase !== 'downloading') return;
        current.cancelRequested = true;
        current.phase = 'canceling';
        try {
            if (current.controller && current.controller.abort) current.controller.abort();
        } catch (err) {}
        updateDialogCloseLabel('canceling');
        renderProgressState(current);
        focusDialog();
    }

    function prepareOpen(ctx) {
        if (state.swState === 'idle') ensureOfflineShell();
        Promise.resolve(state.readyPromise).then(function () {
            if (current !== ctx) return;
            if (!state.supported) {
                renderUnsupported(ctx);
                return;
            }
            if (state.busy.has(ctx.filename)) {
                var info = state.busy.get(ctx.filename);
                ctx.phase = 'downloading';
                ctx.controller = info.controller;
                ctx.progress = { loaded: info.loaded || 0, total: info.total || 0, percent: info.percent };
                updateDialogCloseLabel(ctx.phase);
                renderProgressState(ctx);
                attachTask(ctx, info.promise);
                return;
            }
            return cacheContains(ctx.filename).then(function (exists) {
                if (current !== ctx) return;
                var inMeta = state.map.has(ctx.filename);
                if (exists && !inMeta) {
                    return caches.open(CACHE_NAME).then(function (cache) {
                        return deleteCachedSubtitles(cache, ctx.filename).then(function () {
                            return Promise.all([
                                cache.delete(videoKey(ctx.filename)),
                                cache.delete(coverKey(ctx.filename)),
                                cache.delete(danmakuKey(ctx.filename))
                            ]);
                        });
                    }).then(function () {
                        if (current === ctx) startCaching(ctx);
                    });
                }
                if (!exists && inMeta) {
                    caches.open(CACHE_NAME).then(function (cache) {
                        return deleteCachedSubtitles(cache, ctx.filename).then(function () {
                            return Promise.all([
                                cache.delete(coverKey(ctx.filename)),
                                cache.delete(danmakuKey(ctx.filename))
                            ]);
                        });
                    }).catch(function () {});
                    state.entries = state.entries.filter(function (entry) { return entry.filename !== ctx.filename; });
                    rebuildMap();
                    saveMeta(state.entries);
                    paintAllCacheButtons();
                    document.dispatchEvent(new CustomEvent('cache:change', {
                        detail: { filename: ctx.filename, entries: state.entries.slice() }
                    }));
                }
                if (current !== ctx) return;
                if (exists) {
                    ctx.entry = state.map.get(ctx.filename) || {
                        filename: ctx.filename, title: ctx.title, size: 0, cachedAt: ''
                    };
                    renderExists(ctx);
                } else {
                    chooseQualityOrStart(ctx);
                }
            });
        }).catch(function (err) {
            if (window.console && console.warn) console.warn('cache dialog failed', err);
            if (current === ctx) {
                ctx.phase = 'error';
                ctx.error = normalizeError(err, null);
                renderError(ctx);
            }
        });
    }

    function openCacheDialog(trigger, filename, title) {
        if (!filename || current) return;
        ensureModal();
        var ctx = {
            filename: filename,
            title: title || filename,
            trigger: trigger || document.activeElement || null,
            src: trigger && trigger.getAttribute ? trigger.getAttribute('data-cache-src') || '' : '',
            quality: trigger && trigger.getAttribute ? trigger.getAttribute('data-cache-quality') || '' : '',
            triggerQuality: trigger && trigger.getAttribute ? trigger.getAttribute('data-cache-quality') || '' : '',
            qualities: [],
            selectedQuality: 0,
            phase: 'checking',
            controller: null,
            task: null,
            entry: null,
            progress: null,
            error: null,
            cancelRequested: false,
            removing: false
        };
        current = ctx;
        setDialogHeader(txt('library.cache_title'), filename, ctx.title);
        updateDialogCloseLabel('checking');
        modal.root.hidden = false;
        document.body.classList.add('cache-modal-open');
        renderProgressState(ctx);
        focusDialog();
        prepareOpen(ctx);
    }

    // ------------------------------------------------------------ events + init

    function hasCacheUi() {
        return !!(document.querySelector('[data-cache-filename]') || managerPresent());
    }
    function init() {
        rememberLang();
        state.entries = readMeta();
        rebuildMap();
        paintAllCacheButtons();
        if (hasCacheUi()) {
            state.readyPromise = reconcileEntries().then(function () {
                paintAllCacheButtons();
                if (managerPresent()) renderManager();
                updateOpenDialogNote();
            });
        }
        if (window.CURRENT_USER) ensureOfflineShell();
    }

    document.addEventListener('click', function (event) {
        var btn = event.target && event.target.closest
            ? event.target.closest('[data-cache-filename]')
            : null;
        if (!btn) return;
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        var filename = btn.getAttribute('data-cache-filename');
        if (!filename) return;
        var cached = state.map.has(filename);
        if (!window.CURRENT_USER && !cached) {
            if (typeof window.openLoginModal === 'function') {
                window.openLoginModal({
                    message: txt('library.cache_login'),
                    trigger: btn,
                    onSuccess: function () { openCacheDialog(btn, filename, btn.getAttribute('data-cache-title') || filename); }
                });
            } else {
                window.alert(txt('library.cache_login'));
            }
            return;
        }
        openCacheDialog(btn, filename, btn.getAttribute('data-cache-title') || filename);
    });

    document.addEventListener('cache:progress', function (event) {
        var detail = event && event.detail;
        if (!current || !detail || detail.filename !== current.filename || !modal) return;
        if (current.phase === 'preparing') current.phase = 'downloading';
        if (current.phase !== 'downloading' && current.phase !== 'canceling') return;
        current.progress = {
            loaded: Number(detail.loaded) || 0,
            total: Number(detail.total) || 0,
            percent: detail.percent == null ? null : Number(detail.percent)
        };
        updateProgressDOM(current, current.progress);
    });

    document.addEventListener('cache:change', function (event) {
        if (confirming && (!state.map.has(confirming) || (event && event.detail && event.detail.filename === confirming))) {
            confirming = null;
        }
        if (managerPresent()) renderManager();
    });

    document.addEventListener('auth:login', function () {
        if (hasCacheUi()) ensureOfflineShell();
    });

    window.addEventListener('pageshow', function (event) {
        if (!event.persisted) return;
        state.entries = readMeta();
        rebuildMap();
        paintAllCacheButtons();
        if (hasCacheUi()) {
            state.readyPromise = reconcileEntries().then(function () {
                paintAllCacheButtons();
                if (managerPresent()) renderManager();
                updateOpenDialogNote();
            });
        }
        if (window.CURRENT_USER) ensureOfflineShell();
    });

    window.addEventListener('storage', function (event) {
        if (event.key === META_KEY) {
            state.entries = readMeta();
            rebuildMap();
            paintAllCacheButtons();
            if (managerPresent()) renderManager();
            return;
        }
        // The offline player may be open in another tab; repaint the manager
        // when playback progress is written or cleared.
        if ((event.key === PROGRESS_KEY || event.key === null) && managerPresent()) renderManager();
    });

    window.VideoCache = {
        CACHE_NAME: CACHE_NAME,
        SHELL_CACHE: SHELL_CACHE,
        META_KEY: META_KEY,
        getEntries: function () {
            return state.entries.map(function (entry) {
                return {
                    filename: entry.filename,
                    title: entry.title,
                    size: entry.size,
                    cachedAt: entry.cachedAt,
                    quality: entry.quality || '',
                    danmakuCount: entry.danmakuUpdatedAt ? (Number(entry.danmakuCount) || 0) : 0,
                    danmakuUpdatedAt: entry.danmakuUpdatedAt || ''
                };
            });
        },
        isCached: function (filename) { return state.map.has(filename); },
        cacheVideo: cacheVideo,
        updateDanmaku: updateDanmaku,
        removeVideo: removeVideo,
        openDialog: openCacheDialog,
        ensureOfflineShell: ensureOfflineShell,
        refresh: function () {
            return reconcileEntries().then(function () {
                paintAllCacheButtons();
                if (managerPresent()) renderManager();
            });
        },
        getState: function () {
            return {
                supported: state.supported,
                swState: state.swState,
                busy: Array.from(state.busy.keys()),
                danmakuBusy: Array.from(state.danmakuBusy.keys())
            };
        }
    };

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
    else init();
})();
