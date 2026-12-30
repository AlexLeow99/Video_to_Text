/* Online watch progress for normal /player pages.
   Remembers where the viewer stopped in localStorage (same entry format as the
   offline player), marks it on the player, resumes from that position and offers
   continue/replay affordances. Browser-local only; every storage access is
   best-effort and never breaks playback. */
(function () {
    'use strict';

    var WATCH_KEY = 'mikufans.watchProgress.v1';
    var OFFLINE_KEY = 'mikufans.offlineProgress.v1';
    var CACHE_KEY = 'mikufans.videoCache.v1';
    var RESUME_MIN = 2;
    var RESUME_END_GAP = 2;
    var SAVE_INTERVAL = 900;
    var SEEK_END_MARGIN = 0.15;
    var SAVE_END_EPSILON = 0.2;

    var playerWrap = document.querySelector('.player-wrap[data-player-filename]');
    var filename = playerWrap ? String(playerWrap.getAttribute('data-player-filename') || '') : '';
    // Stay on the VideoStage facade so a quality swap keeps the same listeners
    // and the current saved/restored position, never the detached <video>.
    var video = (window.VideoStage && window.VideoStage.video) || document.getElementById('video');
    if (!video || !playerWrap || !filename) return;
    // Guard against a second evaluation on the same player instance.
    if (playerWrap.getAttribute('data-watch-progress-init') === '1') return;
    playerWrap.setAttribute('data-watch-progress-init', '1');

    var resumeBtn = document.getElementById('watchResume');
    var resumeLabel = document.getElementById('watchResumeLabel');
    var chip = document.getElementById('watchProgressChip');
    var titleEl = document.querySelector('.watch-title');
    var pageTitle = titleEl ? String(titleEl.textContent || '').replace(/\s+/g, ' ').trim() : '';

    var FALLBACK_CONTINUE = 'Continue playing';
    var FALLBACK_REPLAY = 'Play again';
    var FALLBACK_FINISHED = 'Finished';
    var FALLBACK_PROGRESS = 'Watched {percent}% · Last at {time}';

    var resumeApplied = false;
    // Last state reflected in the DOM: 'none' | 'resumable' | 'finished'.
    var progressState = 'none';
    // True while a finished video sits at 0:00 untouched. Keeps an idle
    // pagehide/quality-switch from overwriting its "finished" record with 0:00.
    var restoredFinished = false;
    var lastSavedAt = 0;

    // ------------------------------------------------------------ i18n helpers

    function T(key, fallback) {
        if (typeof window.T === 'function') {
            try { return window.T(key, fallback); } catch (err) {}
        }
        return fallback || key;
    }
    function TF(key, params, fallback) {
        if (typeof window.TF === 'function') {
            try { return window.TF(key, params, fallback); } catch (err) {}
        }
        var text = T(key, fallback);
        if (params) {
            Object.keys(params).forEach(function (name) {
                text = text.split('{' + name + '}').join(String(params[name]));
            });
        }
        return text;
    }
    function continueLabel() { return T('library.cache_continue', FALLBACK_CONTINUE); }
    function replayLabel() { return T('library.cache_replay', FALLBACK_REPLAY); }
    function finishedLabel() { return T('library.cache_finished', FALLBACK_FINISHED); }

    function formatTime(seconds) {
        var total = Number(seconds);
        if (!isFinite(total) || total < 0) total = 0;
        total = Math.floor(total);
        var hours = Math.floor(total / 3600);
        var minutes = Math.floor((total % 3600) / 60);
        var secs = total % 60;
        function pad(value) { return (value < 10 ? '0' : '') + value; }
        if (hours > 0) return hours + ':' + pad(minutes) + ':' + pad(secs);
        return minutes + ':' + pad(secs);
    }

    // ------------------------------------------------------------ progress store

    function hasOwn(object, key) {
        return Object.prototype.hasOwnProperty.call(object, key);
    }
    // Mirrors the offline player's thresholds exactly:
    // finished = time >= duration-2 OR time >= duration*0.98
    // resumable = !finished && time >= 2 && (duration-time) > 2
    function rawProgress(time, duration) {
        var t = Number(time);
        var d = Number(duration);
        if (!isFinite(t) || !isFinite(d) || d <= 0) return null;
        t = Math.max(0, Math.min(d, t));
        var finished = t >= d - RESUME_END_GAP || t >= d * 0.98;
        var resumable = !finished && t >= RESUME_MIN && (d - t) > RESUME_END_GAP;
        var percent = Math.round(Math.min(1, Math.max(0, t / d)) * 100);
        if (percent < 0) percent = 0;
        if (percent > 100) percent = 100;
        return { time: t, duration: d, finished: finished, resumable: resumable, percent: percent };
    }
    function normalizeEntry(item) {
        if (!item || typeof item !== 'object' || Array.isArray(item)) return null;
        var time = Number(item.time);
        var duration = Number(item.duration);
        if (!isFinite(time) || !isFinite(duration) || duration <= 0) return null;
        var roundedDuration = Math.round(duration * 10) / 10;
        if (!isFinite(roundedDuration) || roundedDuration <= 0) return null;
        var clamped = Math.max(0, Math.min(duration, time));
        var roundedTime = Math.round(clamped * 10) / 10;
        if (roundedTime > roundedDuration) roundedTime = roundedDuration;
        return {
            time: roundedTime,
            duration: roundedDuration,
            updatedAt: typeof item.updatedAt === 'string' ? item.updatedAt : ''
        };
    }
    function timestampOf(entry) {
        if (!entry || typeof entry.updatedAt !== 'string' || !entry.updatedAt) return 0;
        var parsed = Date.parse(entry.updatedAt);
        return isFinite(parsed) ? parsed : 0;
    }
    // Returns the entries map of a store, or null when the value is unusable.
    function entriesOf(parsed) {
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
        if (parsed.version != null && parsed.version !== 1) return null;
        var source = hasOwn(parsed, 'entries') ? parsed.entries : parsed;
        if (!source || typeof source !== 'object' || Array.isArray(source)) return null;
        return source;
    }
    function readValidEntries(key) {
        var out = {};
        try {
            var raw = window.localStorage.getItem(key);
            if (!raw) return out;
            var source = entriesOf(JSON.parse(raw));
            if (!source) return out;
            Object.keys(source).forEach(function (name) {
                if (!name) return;
                var entry = normalizeEntry(source[name]);
                if (entry) out[name] = entry;
            });
        } catch (err) {
            return {};
        }
        return out;
    }
    // Newest updatedAt wins between the online record and an offline-player
    // record (so a position reached offline resumes here). Missing/invalid
    // timestamps count as 0; a tie prefers watchProgress.
    function bestSavedEntry() {
        var watch = readValidEntries(WATCH_KEY);
        var offline = readValidEntries(OFFLINE_KEY);
        var best = null;
        var bestAt = 0;
        function consider(entry) {
            if (!entry) return;
            var at = timestampOf(entry);
            if (!best || at > bestAt) {
                best = entry;
                bestAt = at;
            }
        }
        if (hasOwn(watch, filename)) consider(watch[filename]);
        if (hasOwn(offline, filename)) consider(offline[filename]);
        return best;
    }
    // Raw entries of a store for read-modify-write, preserving other filenames.
    function readRawEntries(key) {
        try {
            var raw = window.localStorage.getItem(key);
            if (!raw) return {};
            var source = entriesOf(JSON.parse(raw));
            if (!source) return {};
            var copy = {};
            Object.keys(source).forEach(function (name) {
                if (name) copy[name] = source[name];
            });
            return copy;
        } catch (err) {
            return {};
        }
    }
    function writeEntryToStore(key, entry) {
        try {
            var entries = readRawEntries(key);
            entries[filename] = entry;
            window.localStorage.setItem(key, JSON.stringify({ version: 1, entries: entries }));
            return true;
        } catch (err) {
            return false;
        }
    }
    // The browser has cached this video when the cache metadata mentions it
    // (cache.js/offline.html store {version:1,entries:[...]}, older shapes may
    // be a bare array). Only then do we mirror into the offline progress store.
    function isCachedOnBrowser() {
        try {
            var raw = window.localStorage.getItem(CACHE_KEY);
            if (!raw) return false;
            var parsed = JSON.parse(raw);
            var list = Array.isArray(parsed) ? parsed : (parsed && Array.isArray(parsed.entries) ? parsed.entries : null);
            if (!list) return false;
            for (var i = 0; i < list.length; i++) {
                var item = list[i];
                if (item && typeof item === 'object' && item.filename === filename) return true;
            }
            return false;
        } catch (err) {
            return false;
        }
    }
    function persistEntry(entry) {
        var watchOk = writeEntryToStore(WATCH_KEY, entry);
        var offlineOk = false;
        if (isCachedOnBrowser()) offlineOk = writeEntryToStore(OFFLINE_KEY, entry);
        return { watch: watchOk, offline: offlineOk };
    }

    // ------------------------------------------------------------ DOM helpers

    function setState(state) {
        progressState = state;
        try { playerWrap.setAttribute('data-progress-state', state); } catch (err) {}
        if (chip) {
            try { chip.setAttribute('data-progress-state', state); } catch (err) {}
        }
    }
    function showOverlay(label) {
        if (!resumeBtn) return;
        if (resumeLabel) resumeLabel.textContent = label;
        resumeBtn.hidden = false;
    }
    function hideOverlay() {
        if (resumeBtn) resumeBtn.hidden = true;
    }
    function showChip(text) {
        if (!chip) return;
        chip.textContent = text;
        chip.hidden = false;
    }
    function hideChip() {
        if (!chip) return;
        chip.hidden = true;
        chip.textContent = '';
    }
    function markReady() {
        try { playerWrap.setAttribute('data-watch-progress-ready', '1'); } catch (err) {}
    }
    function currentDuration() {
        var duration = Number(video.duration);
        return isFinite(duration) && duration > 0 ? duration : 0;
    }
    function progressText(state) {
        if (!state) return '';
        if (state.finished) return finishedLabel();
        return TF('player.watch_progress', { percent: state.percent, time: formatTime(state.time) }, FALLBACK_PROGRESS);
    }

    // ------------------------------------------------------------ restore

    /* Applied exactly once, when metadata (and therefore duration) is available.
       A quality switch later fires loadedmetadata again on the adopted element;
       resumeApplied keeps that pass from seeking back to the old saved time. */
    function applyInitialProgress() {
        var duration = currentDuration();
        if (!duration) {
            // Metadata duration 0/NaN: never seek or save a position.
            setState('none');
            hideOverlay();
            hideChip();
            markReady();
            return;
        }
        var saved = bestSavedEntry();
        var state = saved ? rawProgress(saved.time, duration) : null;
        if (state && state.resumable) {
            var target = Math.min(state.time, Math.max(0, duration - SEEK_END_MARGIN));
            setState('resumable');
            try { video.currentTime = target; } catch (err) {}
            showOverlay(continueLabel());
            showChip(progressText(state));
        } else if (state && state.finished) {
            // Stay at 0:00: the viewer chooses "Play again" (or presses play)
            // before anything is written over the finished record.
            restoredFinished = true;
            setState('finished');
            showOverlay(replayLabel());
            showChip(finishedLabel());
        } else {
            setState('none');
            hideOverlay();
            hideChip();
        }
        markReady();
    }

    // Current position -> chip text + data-progress-state. The chip shows the
    // live/last position and never appears before 2s unless the video is done.
    function syncChip() {
        var duration = currentDuration();
        if (!duration) {
            hideChip();
            return;
        }
        var current = Number(video.currentTime);
        if (!isFinite(current) || current < 0) current = 0;
        if (restoredFinished && !video.ended && current < RESUME_MIN) {
            setState('finished');
            showChip(finishedLabel());
            return;
        }
        var state = rawProgress(video.ended ? duration : current, duration);
        if (!state) {
            hideChip();
            return;
        }
        if (state.finished) {
            setState('finished');
            showChip(finishedLabel());
            return;
        }
        if (state.time >= RESUME_MIN) {
            setState('resumable');
            showChip(progressText(state));
            return;
        }
        setState('none');
        hideChip();
    }

    // ------------------------------------------------------------ save

    function saveProgress() {
        var duration = currentDuration();
        if (!duration) return null;
        var time = Number(video.currentTime);
        if (!isFinite(time) || time < 0) time = 0;
        var ended = !!video.ended;
        if (ended || (duration - time) <= SAVE_END_EPSILON) time = duration;
        if (time > duration) time = duration;
        // A finished video reopened at 0:00 keeps its "finished" record until
        // the viewer restarts playback or seeks forward; otherwise merely
        // closing the tab would erase the replay affordance.
        if (restoredFinished && !ended && time < RESUME_MIN) return null;
        var roundedDuration = Math.round(duration * 10) / 10;
        var roundedTime = Math.round(time * 10) / 10;
        if (!isFinite(roundedTime) || !isFinite(roundedDuration) || roundedDuration <= 0) return null;
        if (roundedTime < 0) roundedTime = 0;
        if (roundedTime > roundedDuration) roundedTime = roundedDuration;
        var entry = {
            time: roundedTime,
            duration: roundedDuration,
            updatedAt: new Date().toISOString()
        };
        persistEntry(entry);
        lastSavedAt = Date.now();
        return entry;
    }

    // ------------------------------------------------------------ events

    function onLoadedMetadata() {
        if (!resumeApplied) {
            resumeApplied = true;
            applyInitialProgress();
            return;
        }
        // Metadata reloaded by a quality switch: never re-apply the saved
        // position; only refresh the chip for the handed-over current time.
        syncChip();
    }
    function onTimeUpdate() {
        var now = Date.now();
        if (now - lastSavedAt >= SAVE_INTERVAL) {
            lastSavedAt = now;
            saveProgress();
        }
        syncChip();
    }
    function onPlay() {
        var restarting = restoredFinished || progressState === 'finished';
        restoredFinished = false;
        hideOverlay();
        syncChip();
        // Replaying a finished video starts at 0:00: reset the saved record as
        // soon as playback actually begins (a rejected play() never gets here,
        // so the finished affordance survives when playback could not start).
        if (restarting && !video.ended) {
            var current = Number(video.currentTime);
            if (!isFinite(current) || current < RESUME_MIN) saveProgress();
        }
    }
    function onPause() {
        saveProgress();
        syncChip();
    }
    function onSeeked() {
        var current = Number(video.currentTime);
        if (video.ended || (isFinite(current) && current >= RESUME_MIN)) restoredFinished = false;
        saveProgress();
        syncChip();
    }
    function onEnded() {
        restoredFinished = false;
        saveProgress();
        syncChip();
    }
    function onPageHide() {
        saveProgress();
    }
    function onVisibilityChange() {
        if (document.visibilityState === 'hidden' || document.hidden) saveProgress();
    }
    // Seamless quality handover keeps the timestamp in the adopted element; any
    // loadedmetadata/seeked events from that swap must not restore the old saved
    // position or bring back a dismissed overlay.
    function onStageChange() {
        if (!video.paused && !video.ended) hideOverlay();
        syncChip();
    }
    function onResumeClick() {
        if (!resumeBtn) return;
        // Finished/replay state: restart from the beginning. A resumable state
        // is already positioned at the saved time by applyInitialProgress.
        if (progressState === 'finished' || video.ended) {
            try { video.currentTime = 0; } catch (err) {}
        }
        var promise = null;
        try { promise = video.play(); } catch (err) { promise = null; }
        if (promise && typeof promise.catch === 'function') promise.catch(function () {});
    }

    // ------------------------------------------------------------ init

    if (resumeBtn) {
        if (pageTitle) resumeBtn.setAttribute('title', pageTitle);
        resumeBtn.addEventListener('click', onResumeClick);
    }
    setState('none');

    video.addEventListener('loadedmetadata', onLoadedMetadata);
    video.addEventListener('timeupdate', onTimeUpdate);
    video.addEventListener('play', onPlay);
    video.addEventListener('pause', onPause);
    video.addEventListener('seeked', onSeeked);
    video.addEventListener('ended', onEnded);
    document.addEventListener('video:stagechange', onStageChange);
    window.addEventListener('pagehide', onPageHide);
    window.addEventListener('beforeunload', onPageHide);
    document.addEventListener('visibilitychange', onVisibilityChange);

    // Metadata may already be available when this deferred script runs.
    if (video.readyState >= 1) onLoadedMetadata();

    // Small diagnostic surface for tests/debugging; not required by playback.
    window.MikuFansPlayerProgress = {
        state: function () { return progressState; },
        applied: function () { return resumeApplied; },
        bestSavedEntry: function () { return bestSavedEntry(); },
        saveNow: function () { return saveProgress(); },
        syncChip: function () { syncChip(); }
    };
})();
