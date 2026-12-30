(function () {
    'use strict';

    var video = document.getElementById('editVideo');
    var input = document.getElementById('subtitle');
    var overlay = document.getElementById('editSubtitlePreview');
    var meta = document.getElementById('subtitlePreviewMeta');
    var statusEl = document.getElementById('subtitlePreviewStatus');
    if (!video || !input || !overlay) return;

    var cues = [];
    var issues = 0;
    var activeKey = null;
    var rafId = 0;

    function parseTimestamp(value) {
        var m = /^(?:(\d{1,3}):)?(\d{1,2}):(\d{2})[.,](\d{1,3})$/.exec(String(value).trim());
        if (!m) return null;
        var hours = m[1] ? parseInt(m[1], 10) : 0;
        var minutes = parseInt(m[2], 10);
        var seconds = parseInt(m[3], 10);
        var millis = parseInt((m[4] + '000').slice(0, 3), 10);
        return hours * 3600 + minutes * 60 + seconds + millis / 1000;
    }

    function parseTiming(line) {
        var match = /^(\S+)\s*-->\s*(\S+)(?:\s+.*)?$/.exec(String(line).trim());
        if (!match) return null;
        var start = parseTimestamp(match[1]);
        var end = parseTimestamp(match[2]);
        if (start === null || end === null) return null;
        return { start: start, end: end };
    }

    function decodeEntities(text) {
        if (text.indexOf('&') === -1) return text;
        var area = document.createElement('textarea');
        area.innerHTML = text;
        return area.value;
    }

    function cleanCueText(lines) {
        var raw = lines.join('\n').replace(/<[^>]*>/g, '');
        return decodeEntities(raw).replace(/[ \t]+\n/g, '\n').trim();
    }

    // parseVtt mirrors the cue boundaries the browser's native WebVTT track
    // uses, while also counting malformed lines so the editor can flag them
    // before the user saves.
    function parseVtt(raw) {
        var text = String(raw || '').replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n');
        if (!text.trim()) return { cues: [], issues: 0 };
        var lines = text.split('\n');
        var result = [];
        var issueCount = 0;
        var i = 0;
        while (i < lines.length && !lines[i].trim()) i++;
        if (i >= lines.length) return { cues: [], issues: 0 };
        if (/^WEBVTT(?:\s|$)/.test(lines[i].trim())) {
            i++;
            while (i < lines.length && lines[i].trim() !== '') {
                if (parseTiming(lines[i])) { issueCount++; break; }
                i++;
            }
        } else {
            issueCount++;
        }

        while (i < lines.length) {
            while (i < lines.length && !lines[i].trim()) i++;
            if (i >= lines.length) break;
            var first = lines[i].trim();
            if (/^(NOTE|STYLE|REGION)(?:\s|$)/.test(first)) {
                while (i < lines.length && lines[i].trim() !== '') i++;
                continue;
            }
            var timing = null;
            var timingIndex = i;
            var direct = parseTiming(first);
            if (direct) {
                timing = direct;
            } else if (i + 1 < lines.length) {
                var nextTiming = parseTiming(lines[i + 1]);
                if (nextTiming) { timing = nextTiming; timingIndex = i + 1; }
            }
            if (!timing) {
                issueCount++;
                while (i < lines.length && lines[i].trim() !== '') i++;
                continue;
            }
            if (timing.end <= timing.start) {
                issueCount++;
                while (i < lines.length && lines[i].trim() !== '') i++;
                continue;
            }
            i = timingIndex + 1;
            var payload = [];
            var missingBlank = false;
            while (i < lines.length && lines[i].trim() !== '') {
                if (parseTiming(lines[i])) { missingBlank = true; break; }
                payload.push(lines[i]);
                i++;
            }
            if (missingBlank) issueCount++;
            var cueText = cleanCueText(payload);
            if (!cueText) { issueCount++; continue; }
            result.push({ start: timing.start, end: timing.end, text: cueText });
        }
        result.sort(function (a, b) { return a.start - b.start || a.end - b.end; });
        return { cues: result, issues: issueCount };
    }

    function setStatus() {
        if (statusEl) {
            if (issues > 0) {
                statusEl.textContent = TF('edit.subtitle_preview_warn', { count: cues.length, issues: issues });
            } else if (cues.length > 0) {
                statusEl.textContent = TF('edit.subtitle_preview_ready', { count: cues.length });
            } else {
                statusEl.textContent = T('edit.subtitle_preview_idle');
            }
        }
        if (meta) {
            meta.classList.toggle('is-warn', issues > 0);
            meta.classList.toggle('is-live', issues === 0 && cues.length > 0);
            meta.dataset.cueCount = String(cues.length);
            meta.dataset.issues = String(issues);
        }
    }

    function renderActive(force) {
        if (input.classList.contains('is-feature-hidden')) {
            if (activeKey !== '') {
                activeKey = '';
                overlay.textContent = '';
                overlay.hidden = true;
                overlay.dataset.activeCount = '0';
            }
            return;
        }
        var time = Number.isFinite(video.currentTime) ? video.currentTime : 0;
        var active = [];
        for (var i = 0; i < cues.length; i++) {
            if (time >= cues[i].start && time < cues[i].end) active.push(cues[i]);
        }
        var key = active.map(function (cue) { return cue.start + '|' + cue.end + '|' + cue.text; }).join('\u0001');
        if (!force && key === activeKey) return;
        activeKey = key;
        overlay.textContent = '';
        if (!active.length) {
            overlay.hidden = true;
            overlay.dataset.activeCount = '0';
            return;
        }
        active.forEach(function (cue) {
            var line = document.createElement('div');
            line.className = 'edit-subtitle-line';
            line.textContent = cue.text;
            overlay.appendChild(line);
        });
        overlay.hidden = false;
        overlay.dataset.activeCount = String(active.length);
    }

    function scheduleFrame() {
        if (rafId) return;
        rafId = window.requestAnimationFrame(frame);
    }

    function frame() {
        rafId = 0;
        renderActive(false);
        if (!video.paused && !video.ended) scheduleFrame();
    }

    function refresh() {
        var parsed = parseVtt(input.value);
        cues = parsed.cues;
        issues = parsed.issues;
        setStatus();
        renderActive(true);
    }

    input.addEventListener('input', refresh);
    ['play', 'playing', 'seeking', 'seeked', 'timeupdate', 'loadedmetadata',
        'durationchange', 'pause', 'ended', 'ratechange'].forEach(function (name) {
        video.addEventListener(name, scheduleFrame);
    });
    if (!video.paused && !video.ended) scheduleFrame();
    refresh();
})();
