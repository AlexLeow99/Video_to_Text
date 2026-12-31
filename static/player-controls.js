(function () {
    'use strict';

    var $ = function (id) { return document.getElementById(id); };
    var clamp = function (value, min, max) { return Math.min(Math.max(value, min), max); };

    var dmSelectMenus = [];
    var vctlMenus = [];
    var closeColorPicker = function () {};

    function closeDmSelects(except) {
        dmSelectMenus.forEach(function (menu) {
            if (menu !== except && menu.isOpen()) menu.close(false);
        });
    }
    function closeVctlMenus(except) {
        vctlMenus.forEach(function (menu) {
            if (menu !== except && menu.isOpen()) menu.close(false);
        });
    }

    /* ---------------- custom danmaku mode / size dropdowns ---------------- */
    function initDmSelect(selectId, triggerId, menuId) {
        var select = $(selectId), trigger = $(triggerId), menu = $(menuId);
        if (!select || !trigger || !menu) return;
        var wrap = trigger.closest('.dm-icon-select');
        if (!wrap) return;
        var open = false;

        function items() { return Array.prototype.slice.call(menu.querySelectorAll('.dm-menu-item')); }
        function syncSelection() {
            items().forEach(function (item) {
                var selected = item.dataset.value === select.value;
                item.classList.toggle('is-selected', selected);
                item.setAttribute('aria-selected', selected ? 'true' : 'false');
            });
            var label = wrap.dataset.tooltip || select.getAttribute('aria-label') || '';
            trigger.setAttribute('aria-label', label);
        }
        Array.prototype.forEach.call(select.options, function (option) {
            var item = document.createElement('button');
            item.type = 'button';
            item.className = 'dm-menu-item';
            item.setAttribute('role', 'option');
            item.dataset.value = option.value;
            item.textContent = option.textContent.trim();
            item.addEventListener('click', function () {
                if (select.value !== option.value) {
                    select.value = option.value;
                    select.dispatchEvent(new Event('change', { bubbles: true }));
                }
                close(true);
            });
            menu.appendChild(item);
        });
        function focusItem(delta) {
            var list = items();
            if (!list.length) return;
            var index = list.indexOf(document.activeElement);
            index = index < 0 ? 0 : (index + delta + list.length) % list.length;
            list[index].focus({ preventScroll: true });
        }
        function close(returnFocus) {
            if (!open) return;
            open = false;
            menu.hidden = true;
            trigger.setAttribute('aria-expanded', 'false');
            wrap.classList.remove('is-open');
            if (returnFocus) trigger.focus({ preventScroll: true });
        }
        function show() {
            if (open) return;
            closeDmSelects(instance);
            closeVctlMenus();
            closeColorPicker(false);
            open = true;
            menu.hidden = false;
            trigger.setAttribute('aria-expanded', 'true');
            wrap.classList.add('is-open');
            syncSelection();
            var selected = menu.querySelector('.dm-menu-item.is-selected') || items()[0];
            if (selected) selected.focus({ preventScroll: true });
        }
        trigger.addEventListener('click', function () { if (open) close(true); else show(); });
        trigger.addEventListener('keydown', function (event) {
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                if (!open) show(); else focusItem(event.key === 'ArrowDown' ? 1 : -1);
            }
        });
        menu.addEventListener('keydown', function (event) {
            if (event.key === 'ArrowDown') { event.preventDefault(); focusItem(1); }
            else if (event.key === 'ArrowUp') { event.preventDefault(); focusItem(-1); }
            else if (event.key === 'Home') { event.preventDefault(); var list = items(); if (list[0]) list[0].focus(); }
            else if (event.key === 'End') { event.preventDefault(); var last = items(); if (last.length) last[last.length - 1].focus(); }
            else if (event.key === 'Tab') close(false);
        });
        select.addEventListener('change', syncSelection);
        var instance = { wrap: wrap, close: close, isOpen: function () { return open; } };
        dmSelectMenus.push(instance);
        syncSelection();
    }
    initDmSelect('danmakuMode', 'dmModeBtn', 'dmModeMenu');
    initDmSelect('danmakuSize', 'dmSizeBtn', 'dmSizeMenu');

    /* ---------------- phone composer: segmented mode / size ----------------
       The bottom sheet shows the font-size and position options as proper
       segmented touch buttons. They drive the same hidden selects the desktop
       dropdowns and the send payload use, so both surfaces always agree. */
    function initDmMobileOptions(selectId, attr) {
        var select = $(selectId);
        if (!select) return;
        var buttons = Array.prototype.slice.call(document.querySelectorAll('[' + attr + ']'));
        if (!buttons.length) return;
        function sync() {
            buttons.forEach(function (btn) {
                var on = btn.getAttribute(attr) === select.value;
                btn.classList.toggle('is-active', on);
                btn.setAttribute('aria-pressed', on ? 'true' : 'false');
            });
        }
        buttons.forEach(function (btn) {
            btn.addEventListener('click', function () {
                var value = btn.getAttribute(attr);
                if (!value || select.value === value) return;
                select.value = value;
                select.dispatchEvent(new Event('change', { bubbles: true }));
            });
        });
        select.addEventListener('change', sync);
        sync();
    }
    initDmMobileOptions('danmakuSize', 'data-mobile-dm-size');
    initDmMobileOptions('danmakuMode', 'data-mobile-dm-mode');

    document.addEventListener('click', function (event) {
        var target = event.target;
        dmSelectMenus.forEach(function (menu) {
            if (menu.isOpen() && !menu.wrap.contains(target)) menu.close(false);
        });
    });
    document.addEventListener('keydown', function (event) {
        if (event.key !== 'Escape') return;
        var closed = false;
        dmSelectMenus.forEach(function (menu) {
            if (menu.isOpen()) { menu.close(true); closed = true; }
        });
        if (closed) event.preventDefault();
    });

    /* ---------------- custom color picker ---------------- */
    function normalizeHex(value) {
        var text = String(value || '').trim();
        if (text.charAt(0) !== '#') text = '#' + text;
        if (/^#[0-9a-f]{3}$/i.test(text)) {
            text = '#' + text.charAt(1) + text.charAt(1) + text.charAt(2) + text.charAt(2) + text.charAt(3) + text.charAt(3);
        }
        if (!/^#[0-9a-f]{6}$/i.test(text)) return null;
        return text.toLowerCase();
    }
    function hexToRgb(hex) {
        var value = normalizeHex(hex);
        if (!value) return [255, 255, 255];
        return [parseInt(value.slice(1, 3), 16), parseInt(value.slice(3, 5), 16), parseInt(value.slice(5, 7), 16)];
    }
    function rgbToHsv(r, g, b) {
        r /= 255; g /= 255; b /= 255;
        var max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
        var h = 0;
        if (d) {
            if (max === r) h = 60 * (((g - b) / d) % 6);
            else if (max === g) h = 60 * ((b - r) / d + 2);
            else h = 60 * ((r - g) / d + 4);
        }
        if (h < 0) h += 360;
        return { h: h, s: max ? (d / max) * 100 : 0, v: max * 100 };
    }
    function hsvToHex(h, s, v) {
        h = ((h % 360) + 360) % 360;
        s = clamp(s, 0, 100) / 100;
        v = clamp(v, 0, 100) / 100;
        var c = v * s;
        var x = c * (1 - Math.abs(((h / 60) % 2) - 1));
        var m = v - c;
        var rgb = [0, 0, 0];
        if (h < 60) rgb = [c, x, 0];
        else if (h < 120) rgb = [x, c, 0];
        else if (h < 180) rgb = [0, c, x];
        else if (h < 240) rgb = [0, x, c];
        else if (h < 300) rgb = [x, 0, c];
        else rgb = [c, 0, x];
        return '#' + rgb.map(function (channel) {
            return ('0' + Math.round((channel + m) * 255).toString(16)).slice(-2);
        }).join('');
    }

    var colorControl = $('dmCustomColorControl');
    var colorBtn = $('dmCustomColorBtn');
    var colorPicker = $('dmColorPicker');
    var colorArea = $('dmColorArea');
    var colorMarker = $('dmColorMarker');
    var colorHue = $('dmColorHue');
    var colorPreview = $('dmColorPreview');
    var colorHex = $('dmColorHex');
    var colorDone = $('dmColorDone');
    var colorInput = $('danmakuCustomColor');
    var colorPresets = $('dmColorPresets');
    var colorOpen = false;
    var colorDragging = false;
    var pickerState = { h: 0, s: 100, v: 100 };

    function setCustomColorValue(hex, silent) {
        if (!colorControl) return;
        colorControl.style.setProperty('--dm-custom-color', hex);
        if (!colorInput) return;
        if (colorInput.value !== hex) colorInput.value = hex;
        if (!silent) colorInput.dispatchEvent(new Event('input', { bubbles: true }));
    }
    function paintPicker(hex) {
        if (colorArea) colorArea.style.setProperty('--dm-hue', pickerState.h);
        if (colorMarker) {
            colorMarker.style.left = pickerState.s + '%';
            colorMarker.style.top = (100 - pickerState.v) + '%';
        }
        if (colorHue) colorHue.value = String(Math.round(pickerState.h));
        if (colorPreview) colorPreview.style.setProperty('--dm-picked', hex);
    }
    function commitPickerHsv() {
        var hex = hsvToHex(pickerState.h, pickerState.s, pickerState.v);
        paintPicker(hex);
        if (colorHex) { colorHex.value = hex.toUpperCase(); colorHex.classList.remove('is-invalid'); }
        setCustomColorValue(hex, false);
    }
    function applyPickerHex(hex, fromInput, silent) {
        var value = normalizeHex(hex);
        if (!value) return false;
        var rgb = hexToRgb(value);
        pickerState = rgbToHsv(rgb[0], rgb[1], rgb[2]);
        paintPicker(value);
        if (colorHex && !fromInput) { colorHex.value = value.toUpperCase(); colorHex.classList.remove('is-invalid'); }
        setCustomColorValue(value, silent === true);
        return true;
    }
    function positionColorPicker() {
        if (!colorPicker || !colorBtn || colorPicker.hidden) return;
        var mobileSheet = document.body.classList.contains('watch-mobile-tabs-ready')
            && window.matchMedia && window.matchMedia('(max-width: 760px)').matches;
        if (mobileSheet) {
            // Phones show the picker as a fixed bottom sheet (CSS); clear the
            // desktop anchor offset so it fills the sheet inset instead.
            colorPicker.style.width = '';
            colorPicker.style.left = '';
            colorPicker.style.removeProperty('top');
            colorPicker.style.removeProperty('max-height');
            colorPicker.style.removeProperty('overflow-y');
            colorPicker.classList.remove('is-below');
            colorPicker.dataset.side = 'sheet';
            return;
        }
        // The picker is always anchored directly above the palette button by
        // CSS. JS only clamps X so a narrow viewport cannot overflow; there is
        // no above/below switch and no Y-axis math (same rule as the settings
        // panel). Scrolling brings it under the sticky header, which keeps the
        // higher layer (z-index 100 vs 90).
        var margin = 12;
        var rect = colorBtn.getBoundingClientRect();
        var viewportWidth = document.documentElement.clientWidth || window.innerWidth;
        var width = Math.min(268, viewportWidth - margin * 2);
        var left = Math.min(Math.max(margin, rect.left + rect.width / 2 - width / 2), Math.max(margin, viewportWidth - width - margin));
        var wrap = colorBtn.parentElement;
        var baseLeft = wrap ? wrap.getBoundingClientRect().left : rect.left;
        colorPicker.style.width = width + 'px';
        colorPicker.style.left = Math.round(left - baseLeft) + 'px';
        // Defensive cleanup for any older inline Y/height constraints.
        colorPicker.style.removeProperty('top');
        colorPicker.style.removeProperty('max-height');
        colorPicker.style.removeProperty('overflow-y');
        colorPicker.classList.remove('is-below');
        colorPicker.dataset.side = 'above';
    }
    var colorRepositionFrame = 0;
    function scheduleColorPickerPosition() {
        if (!colorPicker || colorPicker.hidden || colorRepositionFrame) return;
        colorRepositionFrame = window.requestAnimationFrame(function () {
            colorRepositionFrame = 0;
            if (colorPicker && !colorPicker.hidden) positionColorPicker();
        });
    }
    function hideColorPicker(restoreFocus) {
        if (!colorPicker || !colorOpen) return;
        colorOpen = false;
        colorPicker.hidden = true;
        colorControl.classList.remove('is-open');
        colorBtn.setAttribute('aria-expanded', 'false');
        if (restoreFocus) colorBtn.focus({ preventScroll: true });
    }
    closeColorPicker = hideColorPicker;
    function showColorPicker() {
        if (!colorPicker || !colorBtn || !colorInput) return;
        closeDmSelects();
        closeVctlMenus();
        var initial = normalizeHex(colorInput.value) || '#ffffff';
        applyPickerHex(initial, false, true);
        colorOpen = true;
        colorPicker.hidden = false;
        colorControl.classList.add('is-open');
        colorBtn.setAttribute('aria-expanded', 'true');
        positionColorPicker();
        if (colorArea) colorArea.focus({ preventScroll: true });
    }
    if (colorControl && colorBtn && colorPicker && colorInput) {
        if (colorPresets) {
            Array.prototype.forEach.call(document.querySelectorAll('.danmaku-colors .danmaku-color'), function (swatch) {
                var value = normalizeHex(swatch.dataset.color);
                if (!value) return;
                var preset = document.createElement('button');
                preset.type = 'button';
                preset.className = 'dm-color-preset';
                preset.style.setProperty('--preset', value);
                preset.title = value;
                preset.setAttribute('aria-label', T('player.color') + ' ' + value);
                preset.addEventListener('click', function () { applyPickerHex(value, false, false); });
                colorPresets.appendChild(preset);
            });
        }
        var colorsHost = $('danmakuColors');
        if (colorsHost) {
            colorsHost.addEventListener('click', function (event) {
                var swatch = event.target.closest ? event.target.closest('.danmaku-color') : null;
                if (!swatch) return;
                var value = normalizeHex(swatch.dataset.color);
                if (!value) return;
                colorControl.style.setProperty('--dm-custom-color', value);
                if (colorOpen) applyPickerHex(value, false, true);
            });
        }
        colorBtn.addEventListener('click', function () {
            if (colorOpen) hideColorPicker(true); else showColorPicker();
        });
        if (colorArea) {
            colorArea.addEventListener('pointerdown', function (event) {
                colorDragging = true;
                colorArea.focus({ preventScroll: true });
                try { colorArea.setPointerCapture(event.pointerId); } catch (err) {}
                updateColorFromPointer(event);
                event.preventDefault();
            });
            colorArea.addEventListener('pointermove', function (event) {
                if (colorDragging) updateColorFromPointer(event);
            });
            var endColorDrag = function (event) {
                if (!colorDragging) return;
                colorDragging = false;
                try { colorArea.releasePointerCapture(event.pointerId); } catch (err) {}
            };
            colorArea.addEventListener('pointerup', endColorDrag);
            colorArea.addEventListener('pointercancel', endColorDrag);
            colorArea.addEventListener('keydown', function (event) {
                var step = event.shiftKey ? 10 : 5;
                if (event.key === 'ArrowLeft') { event.preventDefault(); pickerState.s = clamp(pickerState.s - step, 0, 100); commitPickerHsv(); }
                else if (event.key === 'ArrowRight') { event.preventDefault(); pickerState.s = clamp(pickerState.s + step, 0, 100); commitPickerHsv(); }
                else if (event.key === 'ArrowUp') { event.preventDefault(); pickerState.v = clamp(pickerState.v + step, 0, 100); commitPickerHsv(); }
                else if (event.key === 'ArrowDown') { event.preventDefault(); pickerState.v = clamp(pickerState.v - step, 0, 100); commitPickerHsv(); }
            });
        }
        function updateColorFromPointer(event) {
            if (!colorArea) return;
            var rect = colorArea.getBoundingClientRect();
            if (!rect.width || !rect.height) return;
            pickerState.s = clamp(((event.clientX - rect.left) / rect.width) * 100, 0, 100);
            pickerState.v = clamp(100 - ((event.clientY - rect.top) / rect.height) * 100, 0, 100);
            commitPickerHsv();
        }
        if (colorHue) {
            colorHue.addEventListener('input', function () {
                pickerState.h = Number(colorHue.value) || 0;
                commitPickerHsv();
            });
        }
        if (colorHex) {
            colorHex.addEventListener('input', function () {
                var raw = colorHex.value.trim();
                if (/^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.test(raw)) {
                    applyPickerHex(normalizeHex(raw), true, false);
                } else {
                    colorHex.classList.toggle('is-invalid', raw.length > 0);
                }
            });
            colorHex.addEventListener('change', function () {
                var value = normalizeHex(colorHex.value);
                if (value) applyPickerHex(value, false, false);
                else applyPickerHex(colorInput.value || '#ffffff', false, true);
            });
            colorHex.addEventListener('keydown', function (event) {
                if (event.key !== 'Enter') return;
                event.preventDefault();
                var value = normalizeHex(colorHex.value);
                if (value) applyPickerHex(value, false, false);
                colorHex.blur();
            });
        }
        if (colorDone) colorDone.addEventListener('click', function () { hideColorPicker(true); });
        document.addEventListener('click', function (event) {
            if (colorOpen && !colorControl.contains(event.target)) hideColorPicker(false);
        });
        document.addEventListener('keydown', function (event) {
            if (event.key === 'Escape' && colorOpen) {
                event.preventDefault();
                hideColorPicker(true);
            }
        });
        window.addEventListener('scroll', scheduleColorPickerPosition, { passive: true });
        window.addEventListener('resize', scheduleColorPickerPosition);
        if (typeof ResizeObserver === 'function') {
            new ResizeObserver(scheduleColorPickerPosition).observe(colorPicker);
        }
        applyPickerHex(normalizeHex(colorInput.value) || '#ffffff', false, true);
        colorControl.style.setProperty('--dm-custom-color', normalizeHex(colorInput.value) || '#ffffff');
        var activeSwatch = document.querySelector('.danmaku-color.active');
        if (activeSwatch && normalizeHex(activeSwatch.dataset.color)) {
            colorControl.style.setProperty('--dm-custom-color', normalizeHex(activeSwatch.dataset.color));
        }
    }

    /* ---------------- custom video controls ---------------- */
    // Stable facade: the real <video> element can be swapped for a pre-buffered
    // one during a seamless quality change (see video-stage.js).
    var video = window.VideoStage ? window.VideoStage.video : $('video');
    var playerWrap = document.querySelector('.player-wrap');
    var videoControls = $('videoControls');
    if (!video || !playerWrap || !videoControls) return;

    var playBtn = $('videoPlayBtn');
    var seek = $('videoSeek');
    var seekWrap = $('videoSeekWrap');
    var seekPreview = $('videoSeekPreview');
    var currentLabel = $('videoCurrent');
    var durationLabel = $('videoDuration');
    var speedBtn = $('videoSpeedBtn');
    var speedLabel = $('videoSpeedLabel');
    var speedMenu = $('videoSpeedMenu');
    var speedWrap = $('videoSpeedWrap');
    var qualityBtn = $('videoQualityBtn');
    var qualityLabel = $('videoQualityLabel');
    var qualityMenu = $('videoQualityMenu');
    var qualityWrap = $('videoQualityWrap');
    var subtitleBtn = $('videoSubtitleBtn');
    var subtitleMenu = $('videoSubtitleMenu');
    var subtitleWrap = $('videoSubtitleWrap');
    var muteBtn = $('videoMuteBtn');
    var volumeInput = $('videoVolume');
    var pipBtn = $('videoPipBtn');
    var fullscreenBtn = $('videoFullscreenBtn');

    function formatTime(seconds) {
        var total = Math.max(0, Math.floor(Number(seconds) || 0));
        var hours = Math.floor(total / 3600);
        var minutes = Math.floor((total % 3600) / 60);
        var secs = total % 60;
        if (hours > 0) return hours + ':' + ('0' + minutes).slice(-2) + ':' + ('0' + secs).slice(-2);
        return minutes + ':' + ('0' + secs).slice(-2);
    }
    function formatRate(rate) { return String(Number(rate)) + 'x'; }
    function menuIsOpen(menu) { return menu && !menu.hidden; }
    function anyVctlMenuOpen() { return vctlMenus.some(function (menu) { return menu.isOpen(); }); }
    var hoverControls = false;
    var pointerInPlayer = false;
    var lastPointerWasMouse = false;
    var lastPointerType = '';
    var idleTimer = 0;
    var IDLE_HIDE_DELAY = 2600;
    var LEAVE_HIDE_DELAY = 500;
    function hasKeyboardFocusInControls() {
        var activeElement = document.activeElement;
        return !!(activeElement && videoControls.contains(activeElement) && activeElement.matches && activeElement.matches(':focus-visible'));
    }
    function markPointerType(event) {
        if (event && event.pointerType) {
            lastPointerType = event.pointerType;
            lastPointerWasMouse = event.pointerType === 'mouse';
        }
    }
    function scheduleIdle(delay) {
        clearTimeout(idleTimer);
        if (hoverControls || draggingSeek || anyVctlMenuOpen() || hasKeyboardFocusInControls()) return;
        // Controls hide after inactivity while playing OR paused, so a paused
        // frame can be inspected without the seek bar over it. Mouse users bring
        // them back by pointing at the player; touch users tap the video. Leaving
        // the player with a mouse hides the bar after 0.5s; otherwise the roomier
        // 2.6s idle window keeps controls from feeling twitchy.
        var wait = typeof delay === 'number' ? delay
            : (pointerInPlayer || !lastPointerWasMouse ? IDLE_HIDE_DELAY : LEAVE_HIDE_DELAY);
        idleTimer = window.setTimeout(function () {
            if (!hoverControls && !draggingSeek && !anyVctlMenuOpen() && !hasKeyboardFocusInControls()) {
                playerWrap.classList.add('controls-idle');
            }
        }, wait);
    }
    function showControls(restartTimer) {
        playerWrap.classList.remove('controls-idle');
        clearTimeout(idleTimer);
        if (restartTimer !== false) scheduleIdle();
    }
    // Touch devices have no hover: tapping the video toggles the control bar
    // instead of changing playback, so frames can be inspected and controls
    // summoned/hidden with one finger. Play/pause stays on the control button.
    function toggleControlsFromTap() {
        clearTimeout(idleTimer);
        if (playerWrap.classList.contains('controls-idle')) {
            showControls(true);
        } else if (!draggingSeek && !anyVctlMenuOpen()) {
            playerWrap.classList.add('controls-idle');
        }
    }
    function syncPlayState() {
        var playing = !video.paused && !video.ended;
        videoControls.classList.toggle('is-playing', playing);
        var label = playing ? T('player.video_pause') : T('player.video_play');
        if (playBtn) {
            playBtn.setAttribute('aria-label', label);
            playBtn.dataset.tooltip = label;
        }
    }
    function togglePlay() {
        if (video.paused || video.ended) {
            var promise = video.play();
            if (promise && promise.catch) promise.catch(function () {});
        } else {
            video.pause();
        }
    }

    var draggingSeek = false;
    function syncProgress() {
        if (!seek) return;
        var duration = Number(video.duration);
        if (!isFinite(duration) || duration < 0) duration = 0;
        var current = Number(video.currentTime) || 0;
        var ratio = draggingSeek ? (Number(seek.value) / 1000) : (duration > 0 ? clamp(current / duration, 0, 1) : 0);
        var playedPct = ratio * 100;
        var bufferedPct = 0;
        try {
            if (video.buffered && video.buffered.length) {
                bufferedPct = duration > 0 ? clamp(video.buffered.end(video.buffered.length - 1) / duration * 100, 0, 100) : 0;
            }
        } catch (err) {}
        if (bufferedPct < playedPct) bufferedPct = playedPct;
        if (!draggingSeek) seek.value = String(Math.round(ratio * 1000));
        seek.style.setProperty('--played', playedPct.toFixed(2) + '%');
        seek.style.setProperty('--buffered', bufferedPct.toFixed(2) + '%');
        seek.disabled = !(duration > 0);
        var timeText = formatTime(draggingSeek ? ratio * duration : current) + ' / ' + formatTime(duration);
        if (seek.getAttribute('aria-valuetext') !== timeText) seek.setAttribute('aria-valuetext', timeText);
        if (currentLabel) currentLabel.textContent = formatTime(draggingSeek ? ratio * duration : current);
        if (durationLabel) durationLabel.textContent = formatTime(duration);
    }
    function seekPreviewAt(event) {
        if (!seekPreview || !seek || !seekWrap || seek.disabled) return;
        if (event.pointerType === 'touch') return;
        var duration = Number(video.duration);
        if (!isFinite(duration) || duration <= 0) return;
        var rect = seekWrap.getBoundingClientRect();
        var ratio = clamp((event.clientX - rect.left) / Math.max(1, rect.width), 0, 1);
        var left = clamp(event.clientX - rect.left, 28, Math.max(28, rect.width - 28));
        seekPreview.hidden = false;
        seekPreview.textContent = formatTime(ratio * duration);
        seekPreview.style.left = Math.round(left) + 'px';
    }
    if (playBtn) playBtn.addEventListener('click', togglePlay);
    if (video) {
        video.addEventListener('click', function (event) {
            var activeVideo = window.VideoStage && window.VideoStage.current ? window.VideoStage.current() : video;
            if (event.target !== activeVideo) return;
            if (lastPointerType === 'touch') {
                toggleControlsFromTap();
                return;
            }
            togglePlay();
        });
        video.addEventListener('play', function () { syncPlayState(); showControls(true); });
        video.addEventListener('pause', function () { syncPlayState(); showControls(true); });
        video.addEventListener('ended', function () { syncPlayState(); showControls(true); });
    }
    playerWrap.addEventListener('pointerenter', function (event) {
        markPointerType(event);
        if (event.pointerType === 'touch') return;
        pointerInPlayer = true;
        showControls(true);
    });
    playerWrap.addEventListener('pointerleave', function (event) {
        markPointerType(event);
        if (event.pointerType === 'touch') return;
        pointerInPlayer = false;
        scheduleIdle(LEAVE_HIDE_DELAY);
    });
    playerWrap.addEventListener('pointermove', function (event) {
        markPointerType(event);
        if (event.pointerType === 'touch') return;
        pointerInPlayer = true;
        showControls(true);
    });
    playerWrap.addEventListener('pointerdown', function (event) {
        markPointerType(event);
        pointerInPlayer = true;
        if (event.pointerType === 'touch') return;
        showControls(true);
    });
    videoControls.addEventListener('pointerenter', function (event) {
        markPointerType(event);
        if (event.pointerType === 'touch') return;
        pointerInPlayer = true;
        hoverControls = true;
        showControls(true);
    });
    videoControls.addEventListener('pointerleave', function (event) {
        markPointerType(event);
        if (event.pointerType === 'touch') return;
        hoverControls = false;
        scheduleIdle(!pointerInPlayer && lastPointerWasMouse ? LEAVE_HIDE_DELAY : IDLE_HIDE_DELAY);
    });
    videoControls.addEventListener('focusin', function () { showControls(false); });
    videoControls.addEventListener('keydown', function () { showControls(true); });
    videoControls.addEventListener('focusout', function () { window.setTimeout(function () { if (!videoControls.contains(document.activeElement)) showControls(true); }, 0); });
    if (seek) {
        seek.addEventListener('pointerdown', function () { draggingSeek = true; if (seekPreview) seekPreview.hidden = true; });
        seek.addEventListener('input', function () {
            var duration = Number(video.duration);
            if (isFinite(duration) && duration > 0) video.currentTime = (Number(seek.value) / 1000) * duration;
        });
        var endSeek = function () {
            if (!draggingSeek) return;
            draggingSeek = false;
            if (seekPreview) seekPreview.hidden = true;
            showControls(true);
        };
        seek.addEventListener('change', endSeek);
        seek.addEventListener('pointerup', endSeek);
        seek.addEventListener('pointercancel', endSeek);
        seek.addEventListener('blur', function () { draggingSeek = false; if (seekPreview) seekPreview.hidden = true; });
        seek.addEventListener('keydown', function (event) {
            var duration = Number(video.duration);
            if (!isFinite(duration) || duration <= 0) return;
            var target = null;
            if (event.key === 'ArrowRight' || event.key === 'ArrowLeft') {
                target = video.currentTime + (event.shiftKey ? 10 : 5) * (event.key === 'ArrowRight' ? 1 : -1);
            } else if (event.key === 'Home') target = 0;
            else if (event.key === 'End') target = duration;
            else if (event.key === 'PageUp') target = video.currentTime + 10;
            else if (event.key === 'PageDown') target = video.currentTime - 10;
            if (target === null) return;
            event.preventDefault();
            video.currentTime = clamp(target, 0, duration);
            showControls(true);
        });
        if (seekWrap) {
            seekWrap.addEventListener('pointermove', seekPreviewAt);
            seekWrap.addEventListener('pointerleave', function () { if (seekPreview) seekPreview.hidden = true; });
            seekWrap.addEventListener('pointerdown', function () { if (seekPreview) seekPreview.hidden = true; });
        }
    }

    /* speed menu */
    var rates = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];
    function syncSpeed() {
        var rate = Number(video.playbackRate) || 1;
        if (speedLabel) speedLabel.textContent = formatRate(rate);
        if (speedMenu) {
            Array.prototype.forEach.call(speedMenu.querySelectorAll('.vctl-menu-item'), function (item) {
                var selected = Math.abs(Number(item.dataset.rate) - rate) < 0.001;
                item.classList.toggle('is-selected', selected);
                item.setAttribute('aria-selected', selected ? 'true' : 'false');
            });
        }
    }
    if (speedMenu) {
        rates.forEach(function (rate) {
            var item = document.createElement('button');
            item.type = 'button';
            item.className = 'vctl-menu-item';
            item.setAttribute('role', 'option');
            item.dataset.rate = String(rate);
            item.textContent = formatRate(rate);
            item.addEventListener('click', function () {
                video.playbackRate = rate;
                syncSpeed();
                closeVctlMenu(speedMenuInstance, true);
            });
            speedMenu.appendChild(item);
        });
    }
    video.addEventListener('ratechange', syncSpeed);
    syncSpeed();

    /* subtitle menu */
    var tracks = Array.prototype.slice.call(video.querySelectorAll('track'));
    var subtitleIndex = -1;
    tracks.forEach(function (track, index) {
        if (track.hasAttribute('default')) subtitleIndex = index;
    });
    function applySubtitleModes() {
        tracks.forEach(function (track, index) {
            try { track.track.mode = index === subtitleIndex ? 'showing' : 'disabled'; } catch (err) {}
        });
        if (subtitleBtn) {
            var hasSubs = subtitleIndex >= 0;
            subtitleBtn.classList.toggle('is-active', hasSubs);
            subtitleBtn.setAttribute('aria-pressed', hasSubs ? 'true' : 'false');
        }
        if (subtitleMenu) {
            Array.prototype.forEach.call(subtitleMenu.querySelectorAll('.vctl-menu-item'), function (item) {
                var selected = Number(item.dataset.track) === subtitleIndex;
                item.classList.toggle('is-selected', selected);
                item.setAttribute('aria-selected', selected ? 'true' : 'false');
            });
        }
    }
    if (subtitleMenu) {
        var offItem = document.createElement('button');
        offItem.type = 'button';
        offItem.className = 'vctl-menu-item';
        offItem.setAttribute('role', 'option');
        offItem.dataset.track = '-1';
        offItem.textContent = T('player.subtitles_off');
        offItem.addEventListener('click', function () { subtitleIndex = -1; applySubtitleModes(); closeVctlMenu(subtitleMenuInstance, true); });
        subtitleMenu.appendChild(offItem);
        tracks.forEach(function (track, index) {
            var item = document.createElement('button');
            item.type = 'button';
            item.className = 'vctl-menu-item';
            item.setAttribute('role', 'option');
            item.dataset.track = String(index);
            item.textContent = track.getAttribute('label') || T('player.subtitle_default');
            item.addEventListener('click', function () { subtitleIndex = index; applySubtitleModes(); closeVctlMenu(subtitleMenuInstance, true); });
            subtitleMenu.appendChild(item);
        });
    }
    applySubtitleModes();

    /* quality menu */
    function showPlayerToast(text, isError) {
        var host = document.querySelector('.toasts');
        if (!host) {
            host = document.createElement('div');
            host.className = 'toasts';
            document.body.appendChild(host);
        }
        var toast = document.createElement('div');
        toast.className = 'toast' + (isError ? ' error' : '');
        toast.textContent = text;
        host.appendChild(toast);
        window.setTimeout(function () { toast.classList.add('hide'); }, 3500);
        window.setTimeout(function () { if (toast.parentNode) toast.parentNode.removeChild(toast); }, 4600);
    }
    var qualityMenuInstance = null;
    var qualityItems = qualityMenu ? Array.prototype.slice.call(qualityMenu.querySelectorAll('.vctl-menu-item')) : [];
    var currentQualityItem = null;
    qualityItems.forEach(function (item) {
        if (!currentQualityItem && item.classList.contains('is-selected')) currentQualityItem = item;
    });
    if (!currentQualityItem && qualityItems.length) currentQualityItem = qualityItems[0];
    function qualityItemLabel(item) {
        return item ? (item.dataset.qualityLabel || item.textContent.trim()) : '';
    }
    var qualitySwitch = null;
    var qualityRaf = 0;
    var legacyQualitySeq = 0;
    var QUALITY_OLD_CUSHION = 1.25;
    // The hidden seek takes a few frames while the old stream keeps playing.
    // Compensate with a measured estimate so both playheads land together.
    var QUALITY_LEAD = 0.06;
    var QUALITY_SEEK_ESTIMATE = 0.12;
    var QUALITY_DRIFT_BACK = -0.18;
    var QUALITY_DRIFT_FORWARD = 0.30;
    var QUALITY_SLOW_NOTICE_MS = 5000;
    var QUALITY_MIN_AHEAD = 1.5;
    var QUALITY_MAX_AHEAD = 6.0;

    function qualityText(key, params) {
        if (typeof window.TF === 'function') return window.TF(key, params);
        return T(key);
    }
    function syncQualityUI(item) {
        if (!item) return;
        var pending = qualitySwitch;
        qualityItems.forEach(function (button) {
            var selected = button === item;
            button.classList.toggle('is-selected', selected);
            button.setAttribute('aria-selected', selected ? 'true' : 'false');
            var isPending = !!(pending && pending.item === button);
            button.classList.toggle('is-pending', isPending);
            if (isPending) button.setAttribute('aria-busy', 'true');
            else button.removeAttribute('aria-busy');
        });
        var label = qualityItemLabel(item);
        if (qualityLabel) qualityLabel.textContent = label;
        if (qualityBtn) {
            if (pending) {
                var switching = qualityText('player.quality_switching', {
                    quality: label,
                    current: qualityItemLabel(currentQualityItem)
                });
                qualityBtn.setAttribute('aria-label', switching);
                qualityBtn.dataset.tooltip = switching;
            } else {
                qualityBtn.setAttribute('aria-label', T('player.video_quality') + ': ' + label);
                qualityBtn.dataset.tooltip = T('player.video_quality') + ': ' + label;
            }
        }
    }
    function updateCacheTarget(item) {
        if (!item) return;
        var cacheBtn = $('cacheBtn') || document.querySelector('[data-cache-filename]');
        if (!cacheBtn) return;
        var src = item.dataset.src || '';
        var label = qualityItemLabel(item);
        if (src) cacheBtn.setAttribute('data-cache-src', src);
        if (label) cacheBtn.setAttribute('data-cache-quality', label);
        window.dispatchEvent(new CustomEvent('videoqualitychange', {
            detail: {
                filename: cacheBtn.getAttribute('data-cache-filename') || '',
                src: src,
                quality: label,
                height: Number(item.dataset.quality) || 0
            }
        }));
    }
    function setQualityBusy(on) {
        if (qualityBtn) {
            qualityBtn.classList.toggle('is-switching', !!on);
            if (on) qualityBtn.setAttribute('aria-busy', 'true');
            else qualityBtn.removeAttribute('aria-busy');
        }
        playerWrap.classList.toggle('is-switching-quality', !!on);
    }
    syncQualityUI(currentQualityItem);

    /* ---------------- seamless quality switching ----------------
       The current stream keeps playing while the requested rendition is
       fetched, decoded and buffered in a detached <video>. The handover only
       happens once the new stream is playing (or fully ready when paused) at
       the same position and has enough buffer ahead; then the facade swaps the
       playback element atomically. A slow/network error never pauses the
       current stream: it keeps playing and the switch can be retried/cancelled
       from the quality menu at any time. */
    function bufferedAheadFor(el, time) {
        if (!el) return 0;
        try {
            var buffered = el.buffered;
            for (var i = 0; i < buffered.length; i++) {
                if (time >= buffered.start(i) - 0.06 && time <= buffered.end(i) + 0.06) {
                    return Math.max(0, buffered.end(i) - time);
                }
            }
        } catch (err) {}
        return 0;
    }
    function qualitySlowNotice(sw) {
        if (!sw || sw.slowNotified || Date.now() - sw.startedAt < QUALITY_SLOW_NOTICE_MS) return;
        sw.slowNotified = true;
        showPlayerToast(qualityText('player.quality_slow', {
            current: qualityItemLabel(currentQualityItem)
        }), false);
    }
    function qualityStage() {
        return window.VideoStage && window.VideoStage.supported ? window.VideoStage : null;
    }
    function addQualityOldListeners(sw) {
        var handlers = {
            seeking: function () {
                sw.oldSeeking = true;
            },
            seeked: function () {
                sw.oldSeeking = false;
                if (qualitySwitch === sw) alignPreloader(sw, !sw.old.paused && !sw.old.ended);
            },
            play: function () {
                if (qualitySwitch !== sw || !sw.pre) return;
                try { sw.pre.playbackRate = Number(sw.old.playbackRate) || 1; } catch (err) {}
                if (sw.pre.paused) {
                    var promise = sw.pre.play();
                    if (promise && promise.catch) promise.catch(function () {});
                }
            },
            pause: function () {
                if (qualitySwitch === sw && sw.pre && !sw.pre.paused) {
                    try { sw.pre.pause(); } catch (err) {}
                }
            },
            ratechange: function () {
                if (qualitySwitch === sw && sw.pre) {
                    try { sw.pre.playbackRate = Number(sw.old.playbackRate) || 1; } catch (err) {}
                }
            },
            ended: function () {
                if (qualitySwitch === sw && sw.pre && !sw.pre.paused) {
                    try { sw.pre.pause(); } catch (err) {}
                }
            }
        };
        sw.oldListeners = handlers;
        Object.keys(handlers).forEach(function (type) {
            video.addEventListener(type, handlers[type]);
        });
    }
    function alignPreloader(sw, playing) {
        if (!sw || !sw.pre || !sw.metaReady) return;
        var old = sw.old;
        var target = Number(old.currentTime) || 0;
        if (playing) {
            target += QUALITY_LEAD + (sw.seekEstimate || QUALITY_SEEK_ESTIMATE) * (Number(old.playbackRate) || 1);
        }
        sw.aligning = true;
        sw.alignPlaying = !!playing;
        sw.lastAlign = Date.now();
        try { sw.pre.playbackRate = Number(old.playbackRate) || 1; } catch (err) {}
        try { sw.pre.currentTime = Math.max(0, target); } catch (err) {}
        if (playing) {
            if (sw.pre.paused) {
                var promise = sw.pre.play();
                if (promise && promise.catch) promise.catch(function () {});
            }
        } else if (!sw.pre.paused) {
            try { sw.pre.pause(); } catch (err) {}
        }
    }
    function startQualityPreload(sw) {
        if (!sw || sw.started) return;
        sw.started = true;
        var pre = window.VideoStage.createLoader(sw.item.dataset.src || '');
        sw.pre = pre;
        sw.preListeners = {
            loadedmetadata: function () { onPreMetadata(sw); },
            seeked: function () {
                if (qualitySwitch !== sw) return;
                if (sw.aligning && sw.alignPlaying && sw.lastAlign) {
                    var elapsed = Math.max(0.01, (performance.now() - sw.lastAlign) / 1000);
                    sw.seekEstimate = sw.seekEstimate ? sw.seekEstimate * 0.4 + elapsed * 0.6 : elapsed;
                    sw.seekEstimate = Math.max(0.02, Math.min(0.8, sw.seekEstimate));
                }
                sw.aligning = false;
            },
            error: function () { onPreError(sw); }
        };
        Object.keys(sw.preListeners).forEach(function (type) {
            pre.addEventListener(type, sw.preListeners[type]);
        });
        pre.load();
    }
    function onPreMetadata(sw) {
        if (qualitySwitch !== sw || !sw.pre) return;
        sw.metaReady = true;
        sw.aligning = false;
        try { sw.pre.playbackRate = Number(sw.old.playbackRate) || 1; } catch (err) {}
        alignPreloader(sw, !sw.old.paused && !sw.old.ended);
    }
    function onPreError(sw) {
        if (qualitySwitch !== sw) return;
        cancelQualitySwitch(true);
        showPlayerToast(T('player.quality_failed'), true);
    }
    function releaseQualityResources(sw, adopted) {
        if (!sw) return;
        if (sw.oldListeners) {
            Object.keys(sw.oldListeners).forEach(function (type) {
                try { video.removeEventListener(type, sw.oldListeners[type]); } catch (err) {}
            });
            sw.oldListeners = null;
        }
        if (sw.pre) {
            if (sw.preListeners) {
                Object.keys(sw.preListeners).forEach(function (type) {
                    try { sw.pre.removeEventListener(type, sw.preListeners[type]); } catch (err) {}
                });
                sw.preListeners = null;
            }
            if (!adopted) {
                try { sw.pre.pause(); } catch (err) {}
                if (sw.pre.parentNode) sw.pre.parentNode.removeChild(sw.pre);
                try { sw.pre.removeAttribute('src'); sw.pre.load(); } catch (err) {}
            }
        }
    }
    function stopQualitySwitch(sw, adopted) {
        if (!sw) return;
        if (qualityRaf) {
            window.cancelAnimationFrame(qualityRaf);
            qualityRaf = 0;
        }
        if (qualitySwitch === sw) qualitySwitch = null;
        releaseQualityResources(sw, adopted);
    }
    function cancelQualitySwitch(revertUI) {
        var sw = qualitySwitch;
        if (!sw) return;
        stopQualitySwitch(sw, false);
        if (revertUI !== false) {
            syncQualityUI(currentQualityItem);
            setQualityBusy(false);
        }
    }
    function finishQualitySwitch(sw, success) {
        if (success) {
            // Adopt is already complete; keep the new element's listeners.
            stopQualitySwitch(sw, true);
            currentQualityItem = sw.item;
            syncQualityUI(currentQualityItem);
            updateCacheTarget(currentQualityItem);
            setQualityBusy(false);
            if (sw.slowNotified) {
                showPlayerToast(qualityText('player.quality_switched', {
                    quality: qualityItemLabel(currentQualityItem)
                }), false);
            }
            return;
        }
        stopQualitySwitch(sw, false);
        currentQualityItem = sw.previousItem || currentQualityItem;
        syncQualityUI(currentQualityItem);
        setQualityBusy(false);
        showPlayerToast(T('player.quality_failed'), true);
    }
    function adoptQuality(sw) {
        if (!sw || qualitySwitch !== sw || !sw.pre) return;
        var stage = qualityStage();
        if (!stage || stage.current() !== sw.old) {
            cancelQualitySwitch(true);
            return;
        }
        if (document.pictureInPictureElement || document.hidden) return;
        var old = sw.old;
        var pre = sw.pre;
        var oldPlaying = !old.paused && !old.ended;
        var wasMuted = old.muted;
        var volume = old.volume;
        var rate = Number(old.playbackRate) || 1;
        try { pre.playbackRate = rate; pre.volume = volume; } catch (err) {}
        if (oldPlaying) {
            if (pre.paused || pre.readyState < 3 || old.readyState < 3) return;
            var drift = (Number(pre.currentTime) || 0) - (Number(old.currentTime) || 0);
            if (drift < QUALITY_DRIFT_BACK || drift > QUALITY_DRIFT_FORWARD) {
                if (Date.now() - sw.lastAlign > 250) alignPreloader(sw, true);
                return;
            }
            // The new element is already playing. Stop the old audio and make
            // the new (hidden-until-now) video audible/visible in one task.
            try { old.pause(); } catch (err) {}
            pre.muted = wasMuted;
            if (stage.adopt(pre)) {
                finishQualitySwitch(sw, true);
                return;
            }
            try {
                old.muted = wasMuted;
                var resumed = old.play();
                if (resumed && resumed.catch) resumed.catch(function () {});
            } catch (err) {}
            finishQualitySwitch(sw, false);
            return;
        }
        try { pre.pause(); } catch (err) {}
        try { pre.currentTime = Number(old.currentTime) || 0; } catch (err) {}
        pre.muted = wasMuted;
        if (stage.adopt(pre)) {
            finishQualitySwitch(sw, true);
            return;
        }
        finishQualitySwitch(sw, false);
    }
    function qualityTick() {
        qualityRaf = 0;
        var sw = qualitySwitch;
        if (!sw) return;
        var stage = qualityStage();
        if (!stage || stage.current() !== sw.old) {
            cancelQualitySwitch(true);
            return;
        }
        qualityRaf = window.requestAnimationFrame(qualityTick);
        qualitySlowNotice(sw);
        var old = sw.old;
        if (!sw.started) {
            if (!old.paused && !old.ended) {
                // Do not compete with current playback unless it already has
                // a comfortable cushion; a struggling stream is never starved.
                if (old.readyState < 2 || bufferedAheadFor(old, old.currentTime) < QUALITY_OLD_CUSHION) return;
            } else if (old.readyState < 1 && !old.ended) {
                return;
            }
            startQualityPreload(sw);
            return;
        }
        var pre = sw.pre;
        if (!pre || !sw.metaReady) return;
        var oldPlaying = !old.paused && !old.ended;
        var rate = Number(old.playbackRate) || 1;
        var required = Math.max(QUALITY_MIN_AHEAD, Math.min(QUALITY_MAX_AHEAD, 1.3 * rate));
        try {
            if (Math.abs((Number(pre.playbackRate) || 1) - rate) > 0.001) pre.playbackRate = rate;
        } catch (err) {}
        if (sw.aligning && Date.now() - sw.lastAlign > 700) sw.aligning = false;
        if (sw.oldSeeking || pre.seeking) return;
        if (oldPlaying) {
            if (pre.paused) {
                // Start the hidden playhead as soon as its buffer covers the
                // current position; otherwise keep buffering while old plays.
                if (bufferedAheadFor(pre, old.currentTime) >= Math.min(0.8, required * 0.5)) alignPreloader(sw, true);
                return;
            }
            if (sw.aligning) return;
            var t = Number(old.currentTime) || 0;
            var drift = (Number(pre.currentTime) || 0) - t;
            // Measure readiness from the buffer covering the CURRENT playhead,
            // not from the hidden element's own playhead. Under a tight data
            // cap Chromium throttles hidden video playback, so the loader may
            // buffer steadily but sit stuck at an earlier frame; a single
            // final seek inside the already-buffered range is instant and then
            // hands over cleanly.
            var covered = bufferedAheadFor(pre, t);
            var aligned = pre.readyState >= 3 && drift >= QUALITY_DRIFT_BACK && drift <= QUALITY_DRIFT_FORWARD;
            if (!aligned) {
                if (covered >= required && Date.now() - sw.lastAlign > 250) {
                    alignPreloader(sw, true);
                } else if (pre.readyState < 3 && drift < -0.7 && covered >= 0.8 && Date.now() - sw.lastAlign > 700) {
                    alignPreloader(sw, true);
                }
                return;
            }
            if (covered < required) return;
            adoptQuality(sw);
            return;
        }
        // Paused, ended or preparing to play: align while paused and swap as
        // soon as the requested stream can play at the same position.
        if (!pre.paused) {
            try { pre.pause(); } catch (err) {}
            return;
        }
        if (sw.aligning) return;
        var pausedAt = Number(old.currentTime) || 0;
        if (Math.abs((Number(pre.currentTime) || 0) - pausedAt) > 0.08) {
            if (Date.now() - sw.lastAlign > 250) alignPreloader(sw, false);
            return;
        }
        if (pre.readyState < 3) return;
        adoptQuality(sw);
    }
    function selectQuality(item) {
        if (!item) return;
        var targetSrc = item.dataset.src || '';
        if (!targetSrc) return;
        var stage = qualityStage();
        if (!stage || typeof stage.createLoader !== 'function' || typeof stage.adopt !== 'function') {
            legacySelectQuality(item);
            return;
        }
        if (qualitySwitch) {
            if (item === qualitySwitch.item || item === currentQualityItem) {
                cancelQualitySwitch(true);
                return;
            }
            cancelQualitySwitch(false);
        } else if (item === currentQualityItem) {
            return;
        }
        qualitySwitch = {
            item: item,
            previousItem: currentQualityItem,
            old: stage.current(),
            started: false,
            startedAt: Date.now(),
            lastAlign: 0,
            aligning: false,
            oldSeeking: false,
            metaReady: false,
            seekEstimate: QUALITY_SEEK_ESTIMATE,
            slowNotified: false,
            pre: null,
            preListeners: null,
            oldListeners: null
        };
        setQualityBusy(true);
        syncQualityUI(item);
        showControls(true);
        addQualityOldListeners(qualitySwitch);
        if (qualityRaf) window.cancelAnimationFrame(qualityRaf);
        qualityRaf = window.requestAnimationFrame(qualityTick);
    }
    /* Fallback for browsers without Proxy: the older pause/reload swap. */
    function legacySelectQuality(item) {
        if (!item || item === currentQualityItem) return;
        var targetSrc = item.dataset.src || '';
        if (!targetSrc) return;
        var seq = ++legacyQualitySeq;
        var previousItem = currentQualityItem;
        var wasPlaying = !video.paused && !video.ended;
        var time = Number(video.currentTime) || 0;
        var rate = video.playbackRate || 1;
        var volume = video.volume;
        var muted = video.muted;
        if (qualityBtn) {
            qualityBtn.disabled = true;
            qualityBtn.setAttribute('aria-busy', 'true');
        }
        playerWrap.classList.add('is-switching-quality');
        syncQualityUI(item);
        showControls(true);
        var cleanup = function () {
            video.removeEventListener('loadedmetadata', loaded);
            video.removeEventListener('error', failed);
            if (qualityBtn) {
                qualityBtn.disabled = false;
                qualityBtn.removeAttribute('aria-busy');
            }
            playerWrap.classList.remove('is-switching-quality');
        };
        var loaded = function () {
            if (seq !== legacyQualitySeq) return;
            cleanup();
            var duration = Number(video.duration);
            var targetTime = isFinite(duration) && duration > 0 ? Math.min(time, Math.max(0, duration - 0.05)) : time;
            try { video.currentTime = targetTime; } catch (err) {}
            video.playbackRate = rate;
            video.volume = volume;
            video.muted = muted;
            applySubtitleModes();
            syncSpeed();
            syncVolume();
            currentQualityItem = item;
            syncQualityUI(currentQualityItem);
            updateCacheTarget(currentQualityItem);
            if (wasPlaying) {
                var promise = video.play();
                if (promise && promise.catch) promise.catch(function () {});
            }
        };
        var failed = function () {
            if (seq !== legacyQualitySeq) return;
            cleanup();
            currentQualityItem = previousItem;
            syncQualityUI(currentQualityItem);
            showPlayerToast(T('player.quality_failed'), true);
            if (previousItem && previousItem.dataset.src) {
                video.src = previousItem.dataset.src;
                video.load();
            }
        };
        video.pause();
        video.addEventListener('loadedmetadata', loaded);
        video.addEventListener('error', failed);
        video.src = targetSrc;
        video.load();
    }
    qualityItems.forEach(function (item) {
        item.addEventListener('click', function () {
            closeVctlMenu(qualityMenuInstance, true);
            selectQuality(item);
        });
    });
    document.addEventListener('video:stagechange', function () {
        syncPlayState();
        syncProgress();
        applySubtitleModes();
        if (typeof syncPip === 'function') syncPip();
        try { syncSpeed(); } catch (err) {}
        try { syncVolume(); } catch (err) {}
        showControls(true);
    });

    /* volume */
    function syncVolume() {
        var muted = video.muted || video.volume === 0;
        videoControls.classList.toggle('is-muted', muted);
        var pct = Math.round((muted ? 0 : video.volume) * 100);
        if (volumeInput) {
            volumeInput.value = String(pct);
            volumeInput.style.setProperty('--vol', pct + '%');
        }
        if (muteBtn) {
            var label = muted ? T('player.video_unmute') : T('player.video_mute');
            muteBtn.setAttribute('aria-label', label);
            muteBtn.dataset.tooltip = label;
        }
    }
    if (muteBtn) {
        muteBtn.addEventListener('click', function () {
            if (video.muted || video.volume === 0) {
                if (video.volume === 0) video.volume = 0.7;
                video.muted = false;
            } else {
                video.muted = true;
            }
            syncVolume();
        });
    }
    if (volumeInput) {
        volumeInput.addEventListener('input', function () {
            var value = clamp(Number(volumeInput.value) / 100, 0, 1);
            video.volume = value;
            video.muted = value === 0;
            syncVolume();
        });
    }
    video.addEventListener('volumechange', syncVolume);
    syncVolume();

    /* fullscreen */
    function fullscreenElement() { return document.fullscreenElement || document.webkitFullscreenElement || null; }
    function syncFullscreen() {
        var active = fullscreenElement() === playerWrap;
        videoControls.classList.toggle('is-fullscreen', active);
        if (fullscreenBtn) {
            var label = active ? T('player.video_exit_fullscreen') : T('player.video_fullscreen');
            fullscreenBtn.setAttribute('aria-label', label);
            fullscreenBtn.dataset.tooltip = label;
        }
    }
    if (fullscreenBtn) {
        fullscreenBtn.addEventListener('click', function () {
            if (fullscreenElement()) {
                var exit = document.exitFullscreen || document.webkitExitFullscreen;
                if (exit) { var result = exit.call(document); if (result && result.catch) result.catch(function () {}); }
            } else {
                var enter = playerWrap.requestFullscreen || playerWrap.webkitRequestFullscreen;
                if (enter) { var promise = enter.call(playerWrap); if (promise && promise.catch) promise.catch(function () {}); }
            }
        });
    }
    document.addEventListener('fullscreenchange', syncFullscreen);
    document.addEventListener('webkitfullscreenchange', syncFullscreen);
    syncFullscreen();

    /* picture in picture (only when supported) */
    var syncPip = null;
    if (pipBtn) {
        if (document.pictureInPictureEnabled && video.requestPictureInPicture) {
            pipBtn.hidden = false;
            pipBtn.addEventListener('click', function () {
                var action = document.pictureInPictureElement ? document.exitPictureInPicture() : video.requestPictureInPicture();
                if (action && action.catch) action.catch(function () {});
            });
            syncPip = function () {
                var activeVideo = window.VideoStage && window.VideoStage.current ? window.VideoStage.current() : video;
                var active = document.pictureInPictureElement === activeVideo;
                var label = active ? T('player.video_exit_pip') : T('player.video_pip');
                pipBtn.setAttribute('aria-label', label);
                pipBtn.dataset.tooltip = label;
            };
            video.addEventListener('enterpictureinpicture', syncPip);
            video.addEventListener('leavepictureinpicture', syncPip);
            syncPip();
        } else {
            pipBtn.hidden = true;
        }
    }

    /* shared fixed-position popup menus inside the video controls */
    var speedMenuInstance = null;
    var subtitleMenuInstance = null;
    function positionVctlMenu(menu, trigger) {
        if (!menu || !trigger || menu.hidden) return;
        var margin = 8, gap = 8;
        var rect = trigger.getBoundingClientRect();
        menu.style.maxHeight = Math.max(120, Math.min(260, window.innerHeight - 16)) + 'px';
        var width = menu.offsetWidth;
        var height = menu.offsetHeight;
        var left = clamp(rect.right - width, margin, Math.max(margin, window.innerWidth - width - margin));
        var top = rect.top - gap - height;
        if (top < margin) {
            var below = rect.bottom + gap;
            top = below + height <= window.innerHeight - margin ? below : Math.max(margin, window.innerHeight - margin - height);
        }
        menu.style.left = Math.round(left) + 'px';
        menu.style.top = Math.round(top) + 'px';
    }
    function closeVctlMenu(instance, returnFocus) {
        if (!instance || !instance.isOpen()) return;
        instance.close(returnFocus);
    }
    function initVctlMenu(wrap, trigger, menu, onOpen) {
        if (!wrap || !trigger || !menu) return null;
        var open = false;
        function close(returnFocus) {
            if (!open) return;
            open = false;
            menu.hidden = true;
            trigger.setAttribute('aria-expanded', 'false');
            if (returnFocus) trigger.focus({ preventScroll: true });
            if (!anyVctlMenuOpen()) showControls(true);
        }
        function show() {
            if (open) return;
            closeDmSelects();
            closeColorPicker(false);
            vctlMenus.forEach(function (other) { if (other !== instance && other.isOpen()) other.close(false); });
            open = true;
            menu.hidden = false;
            trigger.setAttribute('aria-expanded', 'true');
            if (onOpen) onOpen();
            showControls(false);
            positionVctlMenu(menu, trigger);
            var selected = menu.querySelector('.vctl-menu-item.is-selected') || menu.querySelector('.vctl-menu-item');
            if (selected) selected.focus({ preventScroll: true });
        }
        function focusItem(delta) {
            var list = Array.prototype.slice.call(menu.querySelectorAll('.vctl-menu-item'));
            if (!list.length) return;
            var index = list.indexOf(document.activeElement);
            index = index < 0 ? 0 : (index + delta + list.length) % list.length;
            list[index].focus({ preventScroll: true });
        }
        trigger.addEventListener('click', function () { if (open) close(true); else show(); });
        trigger.addEventListener('keydown', function (event) {
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                if (!open) show(); else focusItem(event.key === 'ArrowDown' ? 1 : -1);
            }
        });
        menu.addEventListener('keydown', function (event) {
            if (event.key === 'ArrowDown') { event.preventDefault(); focusItem(1); }
            else if (event.key === 'ArrowUp') { event.preventDefault(); focusItem(-1); }
            else if (event.key === 'Home') { event.preventDefault(); var list = menu.querySelectorAll('.vctl-menu-item'); if (list[0]) list[0].focus(); }
            else if (event.key === 'End') { event.preventDefault(); var all = menu.querySelectorAll('.vctl-menu-item'); if (all.length) all[all.length - 1].focus(); }
            else if (event.key === 'Tab') close(false);
        });
        var instance = { wrap: wrap, trigger: trigger, close: close, isOpen: function () { return open; } };
        vctlMenus.push(instance);
        return instance;
    }
    speedMenuInstance = initVctlMenu(speedWrap, speedBtn, speedMenu);
    qualityMenuInstance = initVctlMenu(qualityWrap, qualityBtn, qualityMenu);
    subtitleMenuInstance = initVctlMenu(subtitleWrap, subtitleBtn, subtitleMenu);
    document.addEventListener('click', function (event) {
        vctlMenus.forEach(function (menu) {
            if (menu.isOpen() && !menu.wrap.contains(event.target)) menu.close(false);
        });
    });
    document.addEventListener('keydown', function (event) {
        if (event.key !== 'Escape') return;
        var closed = false;
        vctlMenus.forEach(function (menu) {
            if (menu.isOpen()) { menu.close(true); closed = true; }
        });
        if (closed) event.preventDefault();
    });
    window.addEventListener('scroll', function () { closeVctlMenus(); });
    window.addEventListener('resize', function () { closeVctlMenus(); });

    requestAnimationFrame(function tick() {
        syncProgress();
        requestAnimationFrame(tick);
    });
    syncPlayState();
    syncProgress();
    // Start the idle timer immediately: the bar shows briefly on load and then
    // hides (also while paused); pointing at the player or tapping the video
    // brings it back.
    showControls(true);
})();
