/* Advanced danmaku studio: normalized keyframes, drag editing and BAS input. */
(function () {
    'use strict';
    var studio = document.getElementById('danmakuStudio');
    if (!studio) return;

    var $ = function (id) { return document.getElementById(id); };
    var stage = $('dmStudioStage');
    var stageItem = $('dmStudioItem');
    var keyframeList = $('dmKeyframeList');
    var textInput = $('dmTextInput');
    var fontSize = $('dmFontSize');
    var fontSizeValue = $('dmFontSizeValue');
    var fontFamily = $('dmFontFamily');
    var durationInput = $('dmDuration');
    var easing = $('dmEasing');
    var textColor = $('dmTextColor');
    var strokeColor = $('dmStrokeColor');
    var strokeWidth = $('dmStrokeWidth');
    var strokeWidthValue = $('dmStrokeWidthValue');
    var bold = $('dmBold');
    var shadow = $('dmShadow');
    var keyTime = $('dmKeyTime');
    var keyColor = $('dmKeyColor');
    var xInput = $('dmX');
    var yInput = $('dmY');
    var zInput = $('dmZ');
    var zValue = $('dmZValue');
    var scaleInput = $('dmScale');
    var scaleValue = $('dmScaleValue');
    var opacityInput = $('dmOpacity');
    var opacityValue = $('dmOpacityValue');
    var rotateX = $('dmRotateX');
    var rotateXValue = $('dmRotateXValue');
    var rotateY = $('dmRotateY');
    var rotateYValue = $('dmRotateYValue');
    var rotateZ = $('dmRotateZ');
    var rotateZValue = $('dmRotateZValue');
    var selectedLabel = $('dmSelectedKeyframeLabel');
    var addKeyframeBtn = $('dmAddKeyframe');
    var removeKeyframeBtn = $('dmRemoveKeyframe');
    var previewBtn = $('dmPreviewBtn');
    var sendTimeInput = $('dmSendTime');
    var sendTimeNowBtn = $('dmSendTimeNow');
    var basInput = $('dmBasInput');
    var basSampleBtn = $('dmBasSample');
    var basValidateBtn = $('dmBasValidate');
    var basImportBtn = $('dmBasImport');
    var basFileInput = $('dmBasFile');
    var statusEl = $('dmStudioStatus');
    var sendBtn = $('dmStudioSend');
    var sidePanel = $('danmakuSide');
    var sideTabs = Array.prototype.slice.call(document.querySelectorAll('[data-dm-side-tab]'));
    var sideTabList = $('dmSideTabList');
    var sideTabAdvanced = $('dmSideTabAdvanced');
    var sideTabInk = sidePanel ? sidePanel.querySelector('.danmaku-side-tabs .dm-tab-ink') : null;
    var studioTabInk = studio.querySelector('.dm-studio-tabs .dm-tab-ink');
    var sideListPanel = $('dmSideList');
    var sideListItems = $('dmSideListItems');
    var sideListEmpty = $('dmSideListEmpty');
    var sideListCount = $('dmSideListCount');
    var tabs = Array.prototype.slice.call(studio.querySelectorAll('[data-dm-tab]'));
    var visualPanel = $('dmPanelVisual');
    var basPanel = $('dmPanelBas');
    var playerWrap = document.querySelector('.player-wrap');
    var previewLayer = $('dmPreviewLayer');

    var keyframes = [];
    var selected = 0;
    var duration = 4;
    var initialized = false;
    var sending = false;
    var previewing = false;
    var previewFrame = 0;
    var videoPreviewEl = null;
    var previewEls = [];            // BAS preview objects: [{ el, obj }]
    var previewMode = 'visual';     // 'visual' or 'bas'
    var previewEnd = 0;             // seconds until the running preview finishes
    var previewAnchor = 0;
    var sendTime = 0;
    var previousFocus = null;
    var activeTab = 'visual';
    var editPreviewSuppressed = false;
    var skipTimeCommit = false;
    var dragging = false;
    var dragPointerId = null;
    var dragX = 0;
    var dragY = 0;
    var dragPointerType = 'mouse';
    var TEXTAREA_MAX_HEIGHT = 260;
    var pendingDeleteId = null;
    var deletingId = null;
    var TRASH_ICON = '<svg class="dm-side-delete-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M9 7V4.5h6V7M6.5 7l.9 12.2h9.2L17.5 7M10 10.5v5.5M14 10.5v5.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>';

    var BAS_SAMPLE = [
        'def text title {',
        '    content = "BAS 弹幕"',
        '    fontSize = 6%',
        '    x = 20%',
        '    y = 50%',
        '    anchorX = 0.5',
        '    anchorY = 0.5',
        '    color = 0x80D8FF',
        '    bold = 1',
        '}',
        'set title {',
        '    x = 80%',
        '    y = 50%',
        '    rotateZ = 360',
        '    scale = 1.4',
        '    color = 0xFF9100',
        '} 6s'
    ].join('\n');

    function T(key) { return window.T ? window.T(key) : key; }
    function TF(key, params) { return window.TF ? window.TF(key, params) : T(key); }
    function round(n, digits) { var p = Math.pow(10, digits == null ? 2 : digits); return Math.round(n * p) / p; }
    function clamp(n, lo, hi) { return Math.max(lo, Math.min(hi, n)); }
    function sliderNumberText(value) { return String(round(Number(value), 2)); }
    function fmtTimeMs(sec) {
        var total = Math.max(0, Math.round((Number(sec) || 0) * 1000));
        var h = Math.floor(total / 3600000);
        var m = Math.floor(total / 60000) % 60;
        var s = Math.floor(total / 1000) % 60;
        var ms = total % 1000;
        var mm = (m < 10 ? '0' : '') + m;
        var ss = (s < 10 ? '0' : '') + s;
        var mmm = (ms < 10 ? '00' : (ms < 100 ? '0' : '')) + ms;
        if (h > 0) return h + ':' + mm + ':' + ss + '.' + mmm;
        return mm + ':' + ss + '.' + mmm;
    }
    function fmtListTime(sec) {
        return fmtTimeMs(sec);
    }
    function parseTimeInput(raw) {
        raw = String(raw == null ? '' : raw).trim().replace(',', '.');
        if (!raw) return NaN;
        var parts = raw.split(':');
        var seconds;
        if (parts.length === 1) {
            if (!/^\d+(?:\.\d{1,3})?$/.test(parts[0])) return NaN;
            seconds = Number(parts[0]);
        } else if (parts.length === 2) {
            if (!/^\d+$/.test(parts[0]) || !/^\d{1,2}(?:\.\d{1,3})?$/.test(parts[1])) return NaN;
            if (Number(parts[1]) >= 60) return NaN;
            seconds = Number(parts[0]) * 60 + Number(parts[1]);
        } else if (parts.length === 3) {
            if (!/^\d+$/.test(parts[0]) || !/^\d{1,2}$/.test(parts[1]) || !/^\d{1,2}(?:\.\d{1,3})?$/.test(parts[2])) return NaN;
            if (Number(parts[1]) >= 60 || Number(parts[2]) >= 60) return NaN;
            seconds = Number(parts[0]) * 3600 + Number(parts[1]) * 60 + Number(parts[2]);
        } else {
            return NaN;
        }
        if (!isFinite(seconds) || seconds < 0) return NaN;
        return round(seconds, 3);
    }
    function videoTimeLimit() {
        var d = video ? Number(video.duration) : NaN;
        return isFinite(d) && d > 0 ? d : Infinity;
    }
    function timeIsAllowed(t) {
        return isFinite(t) && t >= 0 && t <= videoTimeLimit() + 0.001;
    }
    function setTimeInputValue(t) {
        sendTime = round(t, 3);
        if (sendTimeInput) {
            sendTimeInput.value = fmtTimeMs(sendTime);
            sendTimeInput.removeAttribute('aria-invalid');
        }
    }
    function showTimeError() {
        if (sendTimeInput) sendTimeInput.setAttribute('aria-invalid', 'true');
        setStatus(T('studio.time_invalid'), 'error');
    }
    function readTimeInput() {
        if (!sendTimeInput) return sendTime;
        var parsed = parseTimeInput(sendTimeInput.value);
        if (!timeIsAllowed(parsed)) {
            showTimeError();
            return null;
        }
        setTimeInputValue(parsed);
        return sendTime;
    }
    function truncateListText(value) {
        var chars = Array.from(String(value || ''));
        if (chars.length <= 160) return chars.join('');
        return chars.slice(0, 160).join('') + '…';
    }
    function danmakuListText(item) {
        if (item.kind === 'bas') {
            var source = String(item.bas || '');
            var match = /(?:^|[;\n])\s*content\s*=\s*"([^"\n]+)"/.exec(source)
                || /(?:^|[;\n])\s*content\s*=\s*'([^'\n]+)'/.exec(source);
            return truncateListText(match ? match[1] : (item.content || 'BAS'));
        }
        return truncateListText(String(item.content || '').replace(/\s+/g, ' ').trim());
    }
    function danmakuKindLabel(kind) {
        kind = kind === 'advanced' || kind === 'bas' ? kind : 'normal';
        return T('danmaku_side.kind_' + kind);
    }
    function viewerCanDeleteDanmaku(item) {
        var viewer = window.CURRENT_USER || '';
        if (!viewer || !sidePanel) return false;
        var owner = sidePanel.getAttribute('data-owner') || '';
        if (owner && viewer === owner) return true;
        return !!item.username && viewer === item.username;
    }
    function deleteAuthorLabel(item) {
        return item.username ? '@' + item.username : T('danmaku_side.anonymous');
    }
    function deleteConfirmText(item) {
        return item.username
            ? TF('danmaku_side.delete_confirm_by', { name: item.username })
            : T('danmaku_side.delete_confirm');
    }
    function deleteAriaLabel(item) {
        return TF('danmaku_side.delete_aria', { name: deleteAuthorLabel(item), time: fmtListTime(item.time) });
    }
    function flashDanmaku(text, isError) {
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
        window.setTimeout(function () { toast.classList.add('hide'); }, 3000);
        window.setTimeout(function () { if (toast.parentNode) toast.parentNode.removeChild(toast); }, 4200);
    }
    function danmakuRow(id) {
        if (!sideListItems) return null;
        var rows = sideListItems.querySelectorAll('.dm-side-row');
        for (var i = 0; i < rows.length; i++) {
            if (rows[i].dataset.id === String(id)) return rows[i];
        }
        return null;
    }
    function beginDelete(item) {
        if (deletingId) return;
        pendingDeleteId = String(item.id);
        renderDanmakuList();
        var target = sideListItems.querySelector('.dm-side-confirm-delete');
        if (target) target.focus({ preventScroll: true });
    }
    function cancelDelete(id) {
        if (deletingId) return;
        pendingDeleteId = null;
        renderDanmakuList();
        var row = danmakuRow(id);
        var target = row ? row.querySelector('.dm-side-delete') : null;
        if (target) target.focus({ preventScroll: true });
    }
    function focusAfterDanmakuDelete(index) {
        if (!sideListItems) return;
        var rows = sideListItems.querySelectorAll('.dm-side-item');
        if (rows.length) {
            rows[Math.max(0, Math.min(index, rows.length - 1))].focus({ preventScroll: true });
        } else if (sideTabList) {
            sideTabList.focus({ preventScroll: true });
        }
    }
    async function confirmDelete(item) {
        var id = String(item.id);
        if (deletingId || pendingDeleteId !== id) return;
        var row = danmakuRow(id);
        var confirmBtn = row ? row.querySelector('.dm-side-confirm-delete') : null;
        var cancelBtn = row ? row.querySelector('.dm-side-confirm-cancel') : null;
        if (!confirmBtn || !cancelBtn) return;
        deletingId = id;
        confirmBtn.disabled = true;
        cancelBtn.disabled = true;
        confirmBtn.textContent = T('danmaku_side.deleting');
        var res, data = {};
        try {
            res = await fetch('/api/danmaku/' + encodeURIComponent(FILENAME) + '/' + encodeURIComponent(id), { method: 'DELETE' });
            data = await res.json().catch(function () { return {}; });
        } catch (err) {
            deletingId = null;
            renderDanmakuList();
            var retry = sideListItems.querySelector('.dm-side-confirm-delete');
            if (retry) retry.focus({ preventScroll: true });
            flashDanmaku(T('danmaku_side.delete_failed'), true);
            return;
        }
        if (res.ok || res.status === 404) {
            var listNow = (window.DanmakuPlayer && window.DanmakuPlayer.getList) ? window.DanmakuPlayer.getList() : [];
            var index = -1;
            for (var i = 0; i < listNow.length; i++) {
                if (String(listNow[i].id) === id) { index = i; break; }
            }
            pendingDeleteId = null;
            deletingId = null;
            var removed = (window.DanmakuPlayer && window.DanmakuPlayer.remove)
                ? window.DanmakuPlayer.remove(item.id) : false;
            if (!removed) renderDanmakuList();
            focusAfterDanmakuDelete(index < 0 ? 0 : index);
            flashDanmaku(T('danmaku_side.deleted'));
            return;
        }
        deletingId = null;
        renderDanmakuList();
        var again = sideListItems.querySelector('.dm-side-confirm-delete');
        if (again) again.focus({ preventScroll: true });
        var message = res.status === 401 ? T('danmaku_side.delete_login')
            : res.status === 403 ? T('danmaku_side.delete_forbidden')
            : (data && data.error) || T('danmaku_side.delete_failed');
        flashDanmaku(message, true);
    }
    function renderDanmakuList() {
        if (!sideListItems || !sideListCount) return;
        var list = (window.DanmakuPlayer && window.DanmakuPlayer.getList)
            ? window.DanmakuPlayer.getList() : [];
        if (pendingDeleteId) {
            var pendingStillThere = false;
            list.forEach(function (item) {
                if (String(item.id) === pendingDeleteId && viewerCanDeleteDanmaku(item)) pendingStillThere = true;
            });
            if (!pendingStillThere) pendingDeleteId = null;
        }
        var scroller = sidePanel ? sidePanel.querySelector('.danmaku-side-body') : null;
        var scrollTop = scroller ? scroller.scrollTop : 0;
        sideListItems.textContent = '';
        sideListCount.textContent = String(list.length);
        if (sideListEmpty) sideListEmpty.hidden = list.length > 0;
        list.forEach(function (item) {
            var kind = item.kind === 'advanced' || item.kind === 'bas' ? item.kind : 'normal';
            var id = String(item.id == null ? '' : item.id);
            var li = document.createElement('li');
            li.className = 'dm-side-row';
            li.dataset.id = id;
            if (pendingDeleteId === id && viewerCanDeleteDanmaku(item)) {
                li.classList.add('is-confirming');
                var confirm = document.createElement('div');
                confirm.className = 'dm-side-confirm';
                confirm.setAttribute('role', 'group');
                var promptText = deleteConfirmText(item);
                confirm.setAttribute('aria-label', promptText);
                var prompt = document.createElement('span');
                prompt.className = 'dm-side-confirm-text';
                prompt.textContent = promptText;
                var del = document.createElement('button');
                del.type = 'button';
                del.className = 'dm-side-confirm-btn dm-side-confirm-delete';
                del.disabled = deletingId === id;
                del.textContent = deletingId === id ? T('danmaku_side.deleting') : T('common.delete');
                del.setAttribute('aria-label', deleteAriaLabel(item));
                var cancel = document.createElement('button');
                cancel.type = 'button';
                cancel.className = 'dm-side-confirm-btn dm-side-confirm-cancel';
                cancel.disabled = deletingId === id;
                cancel.textContent = T('common.cancel');
                confirm.appendChild(prompt);
                confirm.appendChild(del);
                confirm.appendChild(cancel);
                li.appendChild(confirm);
                del.addEventListener('click', function () { confirmDelete(item); });
                cancel.addEventListener('click', function () { cancelDelete(id); });
                confirm.addEventListener('keydown', function (event) {
                    if (event.key === 'Escape') {
                        event.preventDefault();
                        event.stopPropagation();
                        cancelDelete(id);
                    }
                });
            } else {
                var btn = document.createElement('button');
                btn.type = 'button';
                btn.className = 'dm-side-item';
                btn.dataset.id = id;
                var time = document.createElement('span');
                time.className = 'dm-side-time';
                time.textContent = fmtListTime(item.time);
                var text = document.createElement('span');
                text.className = 'dm-side-text';
                text.textContent = danmakuListText(item) || '—';
                var badge = document.createElement('span');
                badge.className = 'dm-side-kind kind-' + kind;
                badge.textContent = danmakuKindLabel(kind);
                btn.appendChild(time);
                btn.appendChild(text);
                btn.appendChild(badge);
                btn.title = (item.username ? '@' + item.username + ' · ' : '')
                    + TF('danmaku_side.jump', { time: fmtListTime(item.time) });
                btn.setAttribute('aria-label', text.textContent + ', ' + badge.textContent
                    + ', ' + TF('danmaku_side.jump', { time: fmtListTime(item.time) }));
                btn.addEventListener('click', function () {
                    if (window.DanmakuPlayer && window.DanmakuPlayer.seek) {
                        window.DanmakuPlayer.seek(item.time);
                    }
                });
                li.appendChild(btn);
                if (viewerCanDeleteDanmaku(item)) {
                    var deleteBtn = document.createElement('button');
                    deleteBtn.type = 'button';
                    deleteBtn.className = 'dm-side-delete';
                    deleteBtn.dataset.dmDelete = id;
                    deleteBtn.title = T('common.delete');
                    deleteBtn.setAttribute('aria-label', deleteAriaLabel(item));
                    deleteBtn.innerHTML = TRASH_ICON;
                    deleteBtn.addEventListener('click', function (event) {
                        event.preventDefault();
                        event.stopPropagation();
                        beginDelete(item);
                    });
                    li.appendChild(deleteBtn);
                }
            }
            sideListItems.appendChild(li);
        });
        if (scroller) scroller.scrollTop = scrollTop;
        // The count badge changes the list tab's width; keep its sliding
        // underline aligned after every list refresh (send/delete/login).
        syncSideTabInk();
    }
    function placeTabInk(ink, tab) {
        if (!ink || !tab) return;
        ink.style.width = tab.offsetWidth + 'px';
        ink.style.transform = 'translate3d(' + tab.offsetLeft + 'px, 0, 0)';
    }
    function syncSideTabInk() {
        placeTabInk(sideTabInk, sideTabs.filter(function (tab) { return tab.classList.contains('active'); })[0]);
    }
    function syncStudioTabInk() {
        placeTabInk(studioTabInk, tabs.filter(function (tab) { return tab.classList.contains('active'); })[0]);
    }
    function syncTabInks() {
        syncSideTabInk();
        syncStudioTabInk();
    }
    function updateSideTabState(mode) {
        var advanced = mode === 'advanced';
        sideTabs.forEach(function (tab) {
            var on = tab.dataset.dmSideTab === mode;
            tab.classList.toggle('active', on);
            tab.setAttribute('aria-selected', on ? 'true' : 'false');
            tab.tabIndex = on ? 0 : -1;
        });
        syncSideTabInk();
        if (sideListPanel) sideListPanel.hidden = advanced;
        studio.hidden = !advanced;
        var sideBody = sidePanel ? sidePanel.querySelector('.danmaku-side-body') : null;
        if (sideBody) sideBody.scrollTop = 0;
        syncEditStageVisibility();
    }
    function syncDanmakuSideHeight() {
        if (!sidePanel || !playerWrap) return;
        if (window.matchMedia && window.matchMedia('(max-width: 1000px)').matches) {
            sidePanel.style.height = '';
            return;
        }
        // While the scroll-away mini player is active the player is fixed;
        // align the side panel to the placeholder that preserves its slot.
        var measure = playerWrap;
        var miniSpacer = document.getElementById('playerMiniSpacer');
        if (miniSpacer && miniSpacer.dataset.active === 'true') measure = miniSpacer;
        var h = Math.round(measure.getBoundingClientRect().height);
        sidePanel.style.height = h > 0 ? h + 'px' : '';
    }
    function setStatus(text, kind) {
        statusEl.textContent = text || '';
        statusEl.classList.remove('is-success', 'is-error');
        if (kind === 'success' || kind === 'error') statusEl.classList.add('is-' + kind);
    }
    function newKeyframe(t, x, y) {
        return { t: t, x: x, y: y, z: 0, rx: 0, ry: 0, rz: 0, scale: 1, opacity: 1, color: '#ffffff' };
    }
    /* Text-drawing danmaku can be a large pasted picture: let the field grow
       with its lines (up to a cap, then it scrolls internally) and shrink back
       when the content gets shorter, instead of editing a huge drawing in a
       two-line box. */
    function syncTextAreaHeight() {
        if (!textInput) return;
        textInput.style.height = 'auto';
        var next = Math.min(Math.max(textInput.scrollHeight + 2, 58), TEXTAREA_MAX_HEIGHT);
        textInput.style.height = next + 'px';
    }
    function initDraft() {
        if (initialized) return;
        initialized = true;
        textInput.value = T('studio.default_text');
        fontFamily.value = 'monospace';
        syncTextAreaHeight();
        duration = 4;
        durationInput.value = String(duration);
        // Start with one keyframe: a single frame keeps the text fixed. Adding a
        // keyframe creates the end frame, and further adds insert midpoints.
        keyframes = [newKeyframe(0, 0.5, 0.5)];
        selected = 0;
    }

    function syncBaseLabels() {
        fontSizeValue.value = sliderNumberText(fontSize.value);
        strokeWidthValue.value = sliderNumberText(strokeWidth.value);
    }
    function syncKeyframeControls() {
        var k = keyframes[selected];
        if (!k) return;
        selectedLabel.textContent = TF('studio.keyframe_label', { n: selected + 1 });
        keyTime.value = round(k.t, 2);
        keyTime.disabled = selected === 0 || selected === keyframes.length - 1;
        xInput.value = round(k.x, 2);
        yInput.value = round(k.y, 2);
        zInput.value = round(k.z, 2);
        zValue.value = sliderNumberText(k.z);
        scaleInput.value = round(k.scale, 2);
        scaleValue.value = sliderNumberText(k.scale);
        opacityInput.value = round(k.opacity, 2);
        opacityValue.value = sliderNumberText(k.opacity);
        rotateX.value = round(k.rx, 2);
        rotateXValue.value = sliderNumberText(k.rx);
        rotateY.value = round(k.ry, 2);
        rotateYValue.value = sliderNumberText(k.ry);
        rotateZ.value = round(k.rz, 2);
        rotateZValue.value = sliderNumberText(k.rz);
        keyColor.value = k.color;
        textColor.value = k.color;
    }
    function renderKeyframeList() {
        keyframeList.innerHTML = '';
        keyframes.forEach(function (k, i) {
            var btn = document.createElement('button');
            btn.type = 'button';
            btn.className = 'dm-kf-btn' + (i === selected ? ' active' : '');
            btn.textContent = TF('studio.keyframe_label', { n: i + 1 }) + ' · ' + round(k.t, 2) + 's';
            btn.setAttribute('aria-pressed', i === selected ? 'true' : 'false');
            btn.addEventListener('click', function () {
                selectKeyframe(i);
            });
            keyframeList.appendChild(btn);
        });
        addKeyframeBtn.disabled = keyframes.length >= 12;
        removeKeyframeBtn.disabled = keyframes.length <= 1;
    }

    function effectKeyframes() {
        if (keyframes.length !== 1) return keyframes;
        var only = keyframes[0];
        // A single editable frame means "stay fixed". The server/renderer
        // require at least two frames, so send two identical ones; a fixed
        // position never turns into motion.
        return [
            Object.assign({}, only, { t: 0 }),
            Object.assign({}, only, { t: duration })
        ];
    }

    function buildEffect() {
        /* Text-drawing danmaku keep their own line breaks, leading spaces and
           trailing layout; only an all-whitespace field falls back to the
           default preview text. */
        var rawText = textInput.value;
        var previewText = rawText.trim() ? rawText : T('studio.default_text');
        return {
            template: 'text',
            content: previewText,
            font_size: Number(fontSize.value) || 5,
            font_family: fontFamily.value || 'monospace',
            bold: bold.checked,
            text_shadow: shadow.checked,
            stroke_width: Number(strokeWidth.value) || 0,
            stroke_color: strokeColor.value || '#000000',
            duration: duration,
            easing: easing.value || 'linear',
            z_index: 1,
            keyframes: effectKeyframes().map(function (k) {
                return {
                    t: round(k.t, 4), x: round(k.x, 4), y: round(k.y, 4), z: round(k.z, 4),
                    rx: round(k.rx, 4), ry: round(k.ry, 4), rz: round(k.rz, 4),
                    scale: round(k.scale, 4), opacity: round(k.opacity, 4), color: k.color
                };
            })
        };
    }

    function applyStageState(state, W, H) {
        if (!state) return;
        DanmakuRenderer.applyState(stageItem, state, W, H);
        // The renderer mirrors the effect's internal z-index. The editing text
        // must stay above the playback controls (z-index 6) so it remains
        // draggable even when it overlaps the progress bar.
        stageItem.style.zIndex = '7';
    }
    function renderStateAt(elapsed) {
        if (!window.DanmakuFX || !window.DanmakuRenderer) return;
        var W = stage.clientWidth, H = stage.clientHeight;
        if (!W || !H) return;
        var effect = buildEffect();
        var state;
        try { state = DanmakuFX.evaluateAdvanced(effect, elapsed); } catch (err) {
            setStatus(err.message || T('studio.invalid_value'), 'error');
            return;
        }
        if (state) applyStageState(state, W, H);
    }
    function syncEditStageVisibility() {
        if (!stage) return;
        var show = !studio.hidden && activeTab === 'visual' && !previewing && !editPreviewSuppressed;
        stage.hidden = !show;
        if (!show) setStageControlsQuiet(false);
        var liveLayer = document.getElementById('danmakuLayer');
        if (liveLayer) liveLayer.classList.toggle('is-editing', show);
    }
    function setStageControlsQuiet(on) {
        if (playerWrap) playerWrap.classList.toggle('dm-stage-hover', !!on);
    }
    function pointerOverStageItem(event) {
        if (!stageItem || !event) return false;
        var rect = stageItem.getBoundingClientRect();
        return event.clientX >= rect.left && event.clientX <= rect.right
            && event.clientY >= rect.top && event.clientY <= rect.bottom;
    }
    function renderStudioPreview() {
        syncEditStageVisibility();
        if (studio.hidden || !stage || stage.hidden) return;
        renderStateAt(keyframes[selected] ? keyframes[selected].t : 0);
    }
    function edited() {
        if (previewing) stopPreview();
        editPreviewSuppressed = false;
        renderStudioPreview();
    }

    function removeVideoPreview() {
        if (videoPreviewEl && videoPreviewEl.parentNode) videoPreviewEl.parentNode.removeChild(videoPreviewEl);
        videoPreviewEl = null;
        previewEls.forEach(function (entry) {
            if (entry && entry.el && entry.el.parentNode) entry.el.parentNode.removeChild(entry.el);
        });
        previewEls = [];
        if (previewLayer) {
            previewLayer.hidden = true;
            previewLayer.removeAttribute('data-preview-mode');
        }
        var liveLayer = document.getElementById('danmakuLayer');
        if (liveLayer) liveLayer.classList.remove('is-previewing');
    }
    function stopPreview(message) {
        cancelAnimationFrame(previewFrame);
        previewFrame = 0;
        removeVideoPreview();
        if (!previewing) return;
        previewing = false;
        if (video && !video.paused) {
            try { video.pause(); } catch (err) {}
        }
        previewBtn.textContent = T('studio.preview');
        previewBtn.setAttribute('aria-pressed', 'false');
        setStatus(message || '', '');
        renderStudioPreview();
    }
    function startPreview() {
        if (!window.DanmakuFX || !window.DanmakuRenderer) return;
        var timeValue = readTimeInput();
        if (timeValue === null) {
            if (sendTimeInput) sendTimeInput.focus();
            return;
        }
        /* Preview follows the active tab: the visual draft on the keyframe tab,
           or the parsed BAS text objects (each with its own delay, duration and
           animation) on the BAS code tab. */
        var mode = activeTab === 'bas' ? 'bas' : 'visual';
        var compiled = null;
        var basObjects = null;
        var previewDuration = duration;
        if (mode === 'bas') {
            var source = String(basInput.value || '').trim();
            if (!source) {
                setStatus(T('studio.bas_empty'), 'error');
                basInput.focus();
                return;
            }
            var parsed;
            try { parsed = DanmakuFX.parseBAS(source); } catch (err) {
                setStatus(TF('studio.bas_invalid', { error: err.message || String(err) }), 'error');
                return;
            }
            basObjects = (parsed && parsed.objects) || [];
            previewDuration = 0;
            basObjects.forEach(function (obj) {
                var start = Number(obj.start) || 0;
                var dur = Number(obj.duration) || 0;
                if (dur > 0 && start + dur > previewDuration) previewDuration = start + dur;
            });
            if (!basObjects.length || !(previewDuration > 0)) {
                setStatus(TF('studio.bas_invalid', { error: T('studio.invalid_value') }), 'error');
                return;
            }
        } else {
            var result = DanmakuFX.validateAdvanced(buildEffect());
            if (!result.ok) {
                setStatus(TF('studio.bas_invalid', { error: (result.errors && result.errors[0] && (result.errors[0].message || result.errors[0])) || T('studio.invalid_value') }), 'error');
                return;
            }
            try { compiled = DanmakuFX.compileAdvanced(result.value); } catch (err) {
                setStatus(err.message || T('studio.invalid_value'), 'error');
                return;
            }
        }
        removeVideoPreview();
        editPreviewSuppressed = true;
        previewMode = mode;
        previewEnd = previewDuration;
        if (previewLayer) {
            previewLayer.setAttribute('data-preview-mode', mode);
            if (mode === 'bas') {
                basObjects.forEach(function (obj, index) {
                    var el = document.createElement('span');
                    el.className = 'danmaku-item danmaku-pro dm-preview-live';
                    el.setAttribute('aria-hidden', 'true');
                    el.setAttribute('data-dm-preview-object', String(index));
                    el.style.visibility = 'hidden';
                    previewLayer.appendChild(el);
                    previewEls.push({ el: el, obj: obj });
                });
            } else {
                videoPreviewEl = document.createElement('span');
                videoPreviewEl.className = 'danmaku-item danmaku-pro dm-preview-live';
                videoPreviewEl.id = 'dmVideoPreview';
                videoPreviewEl.setAttribute('aria-hidden', 'true');
                videoPreviewEl.style.visibility = 'hidden';
                previewLayer.appendChild(videoPreviewEl);
            }
            previewLayer.hidden = false;
            var liveLayer = document.getElementById('danmakuLayer');
            if (liveLayer) liveLayer.classList.add('is-previewing');
        }
        previewing = true;
        syncEditStageVisibility();
        previewAnchor = sendTime;
        var limit = videoTimeLimit();
        if (isFinite(limit) && previewAnchor >= limit) previewAnchor = Math.max(0, limit - 0.001);
        previewBtn.textContent = T('studio.stop_preview');
        previewBtn.setAttribute('aria-pressed', 'true');
        setStatus(T('studio.preview_status'), '');
        if (video) {
            if (Math.abs((Number(video.currentTime) || 0) - previewAnchor) > 0.0005 || video.ended) {
                try { video.currentTime = previewAnchor; } catch (err) {}
            }
            try {
                var played = video.play();
                if (played && played.catch) played.catch(function () {});
            } catch (err) {}
        }
        function tick() {
            if (!previewing) return;
            var playhead = video ? Number(video.currentTime) || 0 : previewAnchor;
            var elapsed = playhead - previewAnchor;
            // A preview is a finite clip: once its own duration has elapsed (or
            // the video ends before it can finish), end it instead of leaving
            // the final frame parked on the player indefinitely.
            if (elapsed >= previewEnd - 0.0005 || (video && video.ended && elapsed >= -0.0005)) {
                stopPreview(T('studio.preview_finished'));
                return;
            }
            var beforeStart = elapsed < -0.0005;
            var t = beforeStart ? 0 : Math.max(0, elapsed);
            if (previewMode === 'bas') {
                var previewW = previewLayer ? previewLayer.clientWidth : 0;
                var previewH = previewLayer ? previewLayer.clientHeight : 0;
                previewEls.forEach(function (entry) {
                    var el = entry.el;
                    var obj = entry.obj;
                    if (!el || !obj) return;
                    var objStart = Number(obj.start) || 0;
                    var objDuration = Number(obj.duration) || 0;
                    var local = elapsed - objStart;
                    if (beforeStart || local < -0.0005 || local > objDuration || !previewW || !previewH) {
                        el.style.visibility = 'hidden';
                        return;
                    }
                    var basState = null;
                    try { basState = obj.evaluate(Math.max(0, Math.min(local, objDuration))); } catch (err) { basState = null; }
                    if (!basState) { el.style.visibility = 'hidden'; return; }
                    el.style.visibility = 'visible';
                    DanmakuRenderer.applyState(el, basState, previewW, previewH);
                });
            } else {
                var state = null;
                try { state = compiled.evaluate(t); } catch (err) { state = null; }
                var stageW = stage.clientWidth || (previewLayer ? previewLayer.clientWidth : 0) || (video ? video.clientWidth : 0);
                var stageH = stage.clientHeight || (previewLayer ? previewLayer.clientHeight : 0) || (video ? video.clientHeight : 0);
                if (state && stageW && stageH) applyStageState(state, stageW, stageH);
                if (state && videoPreviewEl && previewLayer && previewLayer.clientWidth) {
                    if (beforeStart) {
                        videoPreviewEl.style.visibility = 'hidden';
                    } else {
                        videoPreviewEl.style.visibility = 'visible';
                        DanmakuRenderer.applyState(videoPreviewEl, state, previewLayer.clientWidth, previewLayer.clientHeight);
                    }
                }
            }
            previewFrame = requestAnimationFrame(tick);
        }
        previewFrame = requestAnimationFrame(tick);
    }

    function commitTimeInput() {
        if (!sendTimeInput) return true;
        if (skipTimeCommit) {
            skipTimeCommit = false;
            return true;
        }
        var value = parseTimeInput(sendTimeInput.value);
        if (!timeIsAllowed(value)) {
            showTimeError();
            return false;
        }
        if (previewing) stopPreview();
        if (video && !video.paused) {
            try { video.pause(); } catch (err) {}
        }
        setTimeInputValue(value);
        if (video && Math.abs((Number(video.currentTime) || 0) - sendTime) > 0.0005) {
            try { video.currentTime = sendTime; } catch (err) {}
        }
        setStatus('', '');
        editPreviewSuppressed = false;
        if (activeTab === 'visual') renderStudioPreview();
        return true;
    }
    function captureCurrentTime() {
        if (!video) return;
        if (previewing) stopPreview();
        else if (!video.paused) {
            try { video.pause(); } catch (err) {}
        }
        setTimeInputValue(round(Number(video.currentTime) || 0, 3));
        setStatus('', '');
        editPreviewSuppressed = false;
        if (activeTab === 'visual') renderStudioPreview();
    }

    function selectKeyframe(i) {
        if (previewing) stopPreview();
        selected = clamp(i, 0, keyframes.length - 1);
        editPreviewSuppressed = false;
        renderKeyframeList();
        syncKeyframeControls();
        renderStudioPreview();
    }

    fontSize.addEventListener('input', function () { syncBaseLabels(); edited(); });
    fontFamily.addEventListener('change', edited);
    easing.addEventListener('change', edited);
    textInput.addEventListener('input', function () { edited(); syncTextAreaHeight(); });
    bold.addEventListener('change', edited);
    shadow.addEventListener('change', edited);
    strokeColor.addEventListener('input', edited);
    strokeWidth.addEventListener('input', function () { syncBaseLabels(); edited(); });
    textColor.addEventListener('input', function () {
        keyframes.forEach(function (k) { k.color = textColor.value; });
        keyColor.value = textColor.value;
        edited();
    });
    keyColor.addEventListener('input', function () {
        keyframes[selected].color = keyColor.value;
        textColor.value = keyColor.value;
        edited();
    });

    function bindRange(input, valueEl, prop) {
        input.addEventListener('input', function () {
            var value = parseFloat(input.value);
            if (!isFinite(value)) return;
            keyframes[selected][prop] = value;
            if (valueEl) valueEl.value = sliderNumberText(value);
            edited();
        });
    }
    bindRange(zInput, zValue, 'z');
    bindRange(scaleInput, scaleValue, 'scale');
    bindRange(opacityInput, opacityValue, 'opacity');
    bindRange(rotateX, rotateXValue, 'rx');
    bindRange(rotateY, rotateYValue, 'ry');
    bindRange(rotateZ, rotateZValue, 'rz');

    // Numeric entry + +/- buttons for every slider. The range steps are fine
    // (0.01) so typed decimals survive; +/- uses the number input's step.
    function bindSliderNumber(range, numberInput) {
        if (!range || !numberInput) return;
        var min = Number(range.min), max = Number(range.max);
        var increment = Number(numberInput.step) || 1;
        var group = numberInput.closest ? numberInput.closest('.dm-step-group') : null;
        var stepBtns = group ? group.querySelectorAll('.dm-step-btn') : [];
        function canonical(value) { return round(clamp(Number(value), min, max), 2); }
        function apply(value) {
            if (!isFinite(value)) {
                numberInput.value = sliderNumberText(range.value);
                return;
            }
            value = canonical(value);
            range.value = String(value);
            numberInput.value = sliderNumberText(value);
            range.dispatchEvent(new Event('input', { bubbles: true }));
        }
        numberInput.addEventListener('change', function () {
            if (String(numberInput.value).trim() === '') {
                numberInput.value = sliderNumberText(range.value);
                return;
            }
            apply(parseFloat(numberInput.value));
        });
        numberInput.addEventListener('keydown', function (event) {
            if (event.key === 'Enter') {
                event.preventDefault();
                numberInput.blur();
            }
        });
        stepBtns.forEach(function (btn) {
            btn.addEventListener('click', function () {
                var direction = Number(btn.getAttribute('data-step')) || 0;
                if (!direction) return;
                apply(canonical(range.value) + direction * increment);
            });
        });
    }
    bindSliderNumber(fontSize, fontSizeValue);
    bindSliderNumber(strokeWidth, strokeWidthValue);
    bindSliderNumber(zInput, zValue);
    bindSliderNumber(scaleInput, scaleValue);
    bindSliderNumber(opacityInput, opacityValue);
    bindSliderNumber(rotateX, rotateXValue);
    bindSliderNumber(rotateY, rotateYValue);
    bindSliderNumber(rotateZ, rotateZValue);

    function bindPosition(input, prop) {
        input.addEventListener('change', function () {
            var value = round(parseFloat(input.value), 2);
            if (!isFinite(value)) { input.value = round(keyframes[selected][prop], 2); return; }
            value = clamp(value, -1, 2);
            keyframes[selected][prop] = value;
            input.value = value;
            edited();
        });
    }
    bindPosition(xInput, 'x');
    bindPosition(yInput, 'y');
    keyTime.addEventListener('change', function () {
        var value = round(parseFloat(keyTime.value), 2);
        var ok = isFinite(value) && value >= 0 && value <= duration;
        if (selected === 0) ok = ok && value === 0;
        else if (selected === keyframes.length - 1) ok = ok && Math.abs(value - duration) < 0.001;
        else ok = ok && value > keyframes[selected - 1].t + 0.001 && value < keyframes[selected + 1].t - 0.001;
        if (!ok) {
            setStatus(T('studio.invalid_time'), 'error');
            syncKeyframeControls();
            return;
        }
        keyframes[selected].t = value;
        renderKeyframeList();
        edited();
    });
    durationInput.addEventListener('change', function () {
        var next = Number(durationInput.value);
        if (!isFinite(next) || next < 0.2 || next > 60) {
            setStatus(T('studio.invalid_value'), 'error');
            durationInput.value = String(duration);
            return;
        }
        var old = duration;
        if (old > 0 && next !== old) {
            keyframes.forEach(function (k, i) {
                if (i === 0) k.t = 0;
                else if (i === keyframes.length - 1) k.t = next;
                else k.t = round(k.t * next / old, 2);
            });
        }
        duration = next;
        durationInput.value = String(next);
        renderKeyframeList();
        syncKeyframeControls();
        edited();
    });

    addKeyframeBtn.addEventListener('click', function () {
        if (previewing) stopPreview();
        if (keyframes.length >= 12) { setStatus(T('studio.add_max'), 'error'); return; }
        if (keyframes.length === 1) {
            var first = keyframes[0];
            first.t = 0;
            keyframes.push({
                t: duration, x: first.x, y: first.y, z: first.z,
                rx: first.rx, ry: first.ry, rz: first.rz,
                scale: first.scale, opacity: first.opacity, color: first.color
            });
            selectKeyframe(1);
            setStatus('', '');
            return;
        }
        if (selected >= keyframes.length - 1) { setStatus(T('studio.add_after_last'), 'error'); return; }
        var insertIndex = selected + 1;
        var gap = keyframes[insertIndex].t - keyframes[selected].t;
        if (gap < 0.02) { setStatus(T('studio.invalid_time'), 'error'); return; }
        var mid = (keyframes[selected].t + keyframes[insertIndex].t) / 2;
        var state = DanmakuFX.evaluateAdvanced(buildEffect(), mid);
        keyframes.splice(insertIndex, 0, {
            t: round(mid, 2), x: state.x, y: state.y, z: state.z,
            rx: state.rotateX, ry: state.rotateY, rz: state.rotateZ,
            scale: state.scale, opacity: state.opacity, color: state.color
        });
        selectKeyframe(insertIndex);
        setStatus('', '');
    });
    removeKeyframeBtn.addEventListener('click', function () {
        if (previewing) stopPreview();
        if (keyframes.length <= 1) { setStatus(T('studio.remove_min'), 'error'); return; }
        keyframes.splice(selected, 1);
        if (keyframes.length === 1) {
            keyframes[0].t = 0;
            selected = 0;
        } else {
            selected = Math.min(selected, keyframes.length - 1);
        }
        selectKeyframe(selected);
        setStatus('', '');
    });
    previewBtn.addEventListener('click', function () {
        if (previewing) {
            stopPreview();
            // Manual stop returns to editing (auto-finish keeps the stage hidden).
            editPreviewSuppressed = false;
            renderStudioPreview();
        } else {
            startPreview();
        }
    });
    if (sendTimeInput) {
        sendTimeInput.addEventListener('input', function () { sendTimeInput.removeAttribute('aria-invalid'); });
        sendTimeInput.addEventListener('change', commitTimeInput);
        sendTimeInput.addEventListener('keydown', function (event) {
            if (event.key === 'Enter') {
                event.preventDefault();
                commitTimeInput();
            }
        });
    }
    if (sendTimeNowBtn) {
        // Clicking Current time blurs the time field first. Do not let that
        // blur commit the old typed time (and seek the video back) before we
        // capture the actual current playhead.
        sendTimeNowBtn.addEventListener('pointerdown', function () { skipTimeCommit = true; });
        sendTimeNowBtn.addEventListener('pointerup', function () { skipTimeCommit = false; });
        sendTimeNowBtn.addEventListener('pointercancel', function () { skipTimeCommit = false; });
        sendTimeNowBtn.addEventListener('click', function () { skipTimeCommit = false; captureCurrentTime(); });
    }

    /* Drag directly on the stage. Stored values are ratios, never pixels. */
    function endDrag(event) {
        if (!dragging) return;
        dragging = false;
        stage.classList.remove('is-dragging');
        if (dragPointerId !== null && stage.releasePointerCapture) {
            try { stage.releasePointerCapture(dragPointerId); } catch (err) {}
        }
        dragPointerId = null;
        var typ = dragPointerType;
        dragPointerType = 'mouse';
        // If the mouse is still resting on the text after the drag, keep the
        // bar out of the way until the pointer leaves the text.
        setStageControlsQuiet(typ !== 'touch' && pointerOverStageItem(event));
    }
    stage.addEventListener('pointerdown', function (event) {
        if (previewing) stopPreview();
        editPreviewSuppressed = false;
        if (event.pointerType === 'mouse' && event.button !== 0) return;
        dragging = true;
        dragPointerId = event.pointerId;
        dragPointerType = event.pointerType || 'mouse';
        dragX = event.clientX;
        dragY = event.clientY;
        stage.classList.add('is-dragging');
        setStageControlsQuiet(true);
        if (stage.setPointerCapture) {
            try { stage.setPointerCapture(event.pointerId); } catch (err) {}
        }
        event.preventDefault();
    });
    stage.addEventListener('pointermove', function (event) {
        if (!dragging || event.pointerId !== dragPointerId) return;
        var rect = stage.getBoundingClientRect();
        if (!rect.width || !rect.height) return;
        var k = keyframes[selected];
        k.x = clamp(k.x + (event.clientX - dragX) / rect.width, 0, 1);
        k.y = clamp(k.y + (event.clientY - dragY) / rect.height, 0, 1);
        dragX = event.clientX;
        dragY = event.clientY;
        xInput.value = round(k.x, 3);
        yInput.value = round(k.y, 3);
        renderStudioPreview();
    });
    stage.addEventListener('pointerup', endDrag);
    stage.addEventListener('pointercancel', endDrag);
    stage.addEventListener('lostpointercapture', function () {
        if (!dragging) return;
        dragging = false;
        stage.classList.remove('is-dragging');
        dragPointerId = null;
        dragPointerType = 'mouse';
        setStageControlsQuiet(false);
    });
    if (stageItem) {
        stageItem.addEventListener('pointerenter', function (event) {
            if (event.pointerType === 'touch') return;
            if (studio.hidden || activeTab !== 'visual') return;
            setStageControlsQuiet(true);
        });
        stageItem.addEventListener('pointerleave', function () {
            if (!dragging) setStageControlsQuiet(false);
        });
    }
    stage.addEventListener('keydown', function (event) {
        if (previewing) return;
        var step = event.shiftKey ? 0.05 : 0.01;
        var handled = true;
        var k = keyframes[selected];
        if (event.key === 'ArrowLeft') k.x = clamp(k.x - step, 0, 1);
        else if (event.key === 'ArrowRight') k.x = clamp(k.x + step, 0, 1);
        else if (event.key === 'ArrowUp') k.y = clamp(k.y - step, 0, 1);
        else if (event.key === 'ArrowDown') k.y = clamp(k.y + step, 0, 1);
        else handled = false;
        if (handled) {
            event.preventDefault();
            xInput.value = round(k.x, 3);
            yInput.value = round(k.y, 3);
            edited();
        }
    });

    /* BAS tab */
    function basWarningsText(warnings) {
        return (warnings || []).map(function (w) { return typeof w === 'string' ? w : (w.message || w.code || ''); })
            .filter(Boolean).join('; ');
    }
    function validateBas() {
        var source = basInput.value.trim();
        if (!source) {
            setStatus(T('studio.bas_empty'), 'error');
            basInput.focus();
            return null;
        }
        try {
            var parsed = DanmakuFX.parseBAS(source);
            var text = TF('studio.bas_valid', { count: parsed.objects.length });
            var warnings = basWarningsText(parsed.warnings);
            if (warnings) text += ' ' + TF('studio.bas_warnings', { text: warnings });
            setStatus(text, 'success');
            return parsed;
        } catch (err) {
            setStatus(TF('studio.bas_invalid', { error: err.message || String(err) }), 'error');
            return null;
        }
    }
    basSampleBtn.addEventListener('click', function () {
        basInput.value = BAS_SAMPLE;
        setStatus('', '');
        validateBas();
    });
    basValidateBtn.addEventListener('click', validateBas);
    basInput.addEventListener('input', function () { setStatus('', ''); });
    basImportBtn.addEventListener('click', function () { basFileInput.click(); });
    basFileInput.addEventListener('change', function () {
        var file = basFileInput.files && basFileInput.files[0];
        basFileInput.value = '';
        if (!file) return;
        if (file.size > 32768) { setStatus(T('studio.bas_file_too_large'), 'error'); return; }
        var reader = new FileReader();
        reader.onload = function () {
            basInput.value = String(reader.result == null ? '' : reader.result).replace(/^\uFEFF/, '');
            basInput.focus();
            validateBas();
        };
        reader.onerror = function () { setStatus(T('studio.bas_file_read_error'), 'error'); };
        reader.readAsText(file, 'utf-8');
    });

    function activateTab(name, focusTab) {
        stopPreview();
        activeTab = name === 'bas' ? 'bas' : 'visual';
        tabs.forEach(function (tab) {
            var on = tab.dataset.dmTab === activeTab;
            tab.classList.toggle('active', on);
            tab.setAttribute('aria-selected', on ? 'true' : 'false');
            tab.tabIndex = on ? 0 : -1;
        });
        syncStudioTabInk();
        visualPanel.hidden = activeTab !== 'visual';
        basPanel.hidden = activeTab !== 'bas';
        if (activeTab === 'visual') editPreviewSuppressed = false;
        syncEditStageVisibility();
        if (focusTab) {
            var active = tabs.filter(function (t) { return t.dataset.dmTab === activeTab; })[0];
            if (active) active.focus();
        }
        if (activeTab === 'visual') renderStudioPreview();
        if (activeTab === 'visual') syncTextAreaHeight();
        setStatus('', '');
    }
    tabs.forEach(function (tab) {
        tab.addEventListener('click', function () { activateTab(tab.dataset.dmTab, false); });
        tab.addEventListener('keydown', function (event) {
            if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
            event.preventDefault();
            activateTab(activeTab === 'visual' ? 'bas' : 'visual', true);
        });
    });

    function enterAdvanced(trigger) {
        if (deletingId) return;
        pendingDeleteId = null;
        if (!CURRENT_USER) {
            if (window.openLoginModal) {
                window.openLoginModal({
                    message: T('studio.login_to_studio'),
                    onSuccess: function () { enterAdvanced(trigger); }
                });
            } else {
                alert(T('studio.login_to_studio'));
            }
            return;
        }
        editPreviewSuppressed = false;
        initDraft();
        previousFocus = trigger || document.activeElement;
        if (video) video.pause();
        sendTime = round(Number(video && video.currentTime) || 0, 3);
        updateSideTabState('advanced');
        setTimeInputValue(sendTime);
        setStatus('', '');
        activateTab('visual', false);
        renderKeyframeList();
        syncKeyframeControls();
        syncBaseLabels();
        renderStudioPreview();
        var activeStudioTab = tabs.filter(function (tab) { return tab.dataset.dmTab === activeTab; })[0];
        if (activeStudioTab) activeStudioTab.focus({ preventScroll: true });
        if (window.WatchMobileTabs && window.WatchMobileTabs.isMobile && window.WatchMobileTabs.isMobile()) {
            // The mobile tab controller owns the scroll position: it keeps the
            // sticky video + tab bar in view and brings the panel (and its
            // editing controls) directly underneath them.
            if (window.WatchMobileTabs.reveal) window.WatchMobileTabs.reveal();
        } else if (sidePanel && window.matchMedia && window.matchMedia('(max-width: 1000px)').matches) {
            var header = document.querySelector('.site-header');
            var headerHeight = header ? header.getBoundingClientRect().height : 0;
            var panelTop = sidePanel.getBoundingClientRect().top + (window.pageYOffset || document.documentElement.scrollTop || 0);
            window.scrollTo(0, Math.max(0, panelTop - headerHeight - 10));
        }
    }
    function exitAdvanced(restoreFocus, focusListTab) {
        if (studio.hidden) return;
        if (sending) return;
        stopPreview();
        endDrag();
        updateSideTabState('list');
        var target = previousFocus;
        previousFocus = null;
        if (restoreFocus && target && document.contains(target) && target.focus) {
            target.focus({ preventScroll: true });
        } else if (focusListTab && sideTabList) {
            sideTabList.focus({ preventScroll: true });
        }
    }
    if (sideTabList) sideTabList.addEventListener('click', function () { exitAdvanced(false, false); });
    if (sideTabAdvanced) sideTabAdvanced.addEventListener('click', function () { enterAdvanced(sideTabList); });
    document.addEventListener('danmaku:updated', renderDanmakuList);
    document.addEventListener('auth:login', function () {
        pendingDeleteId = null;
        renderDanmakuList();
    });

    async function sendStudio() {
        if (!CURRENT_USER) {
            if (window.openLoginModal) {
                window.openLoginModal({
                    message: T('studio.login_to_studio'),
                    onSuccess: function () { sendStudio(); }
                });
            } else {
                alert(T('studio.login_to_studio'));
            }
            return;
        }
        if (sending) return;
        if (sendTimeInput) {
            var checkedTime = readTimeInput();
            if (checkedTime === null) {
                sendTimeInput.focus();
                return;
            }
        } else {
            sendTime = round(Number(video && video.currentTime) || 0, 3);
        }
        var payload = { time: sendTime };
        if (activeTab === 'visual') {
            if (!textInput.value.trim()) {
                setStatus(T('studio.invalid_text'), 'error');
                textInput.focus();
                return;
            }
            var effect = buildEffect();
            var checked = DanmakuFX.validateAdvanced(effect);
            if (!checked.ok) {
                var message = checked.errors && checked.errors[0];
                setStatus(message && (message.message || message) || T('studio.invalid_value'), 'error');
                return;
            }
            payload.kind = 'advanced';
            // Send our bounded, snake_case model without library-only anchor
            // fields; native X/Y positions use the text's top-left corner.
            payload.effect = effect;
        } else {
            if (!basInput.value.trim()) {
                setStatus(T('studio.bas_empty'), 'error');
                basInput.focus();
                return;
            }
            try { DanmakuFX.parseBAS(basInput.value); } catch (err) {
                setStatus(TF('studio.bas_invalid', { error: err.message || String(err) }), 'error');
                return;
            }
            payload.kind = 'bas';
            payload.bas = basInput.value.trim();
        }
        sending = true;
        sendBtn.disabled = true;
        sendBtn.textContent = T('studio.sending');
        setStatus('', '');
        try {
            var res = await fetch('/api/danmaku/' + encodeURIComponent(FILENAME), {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(payload)
            });
            var data = await res.json().catch(function () { return {}; });
            if (!res.ok) throw new Error(data.error || T('studio.send_failed'));
            if (window.DanmakuPlayer && window.DanmakuPlayer.add) {
                window.DanmakuPlayer.add(data);
            } else {
                insertSorted(data);
                rebuildAt(video.currentTime);
                document.dispatchEvent(new CustomEvent('danmaku:updated'));
            }
            sending = false;
            exitAdvanced(false, true);
        } catch (err) {
            setStatus(err.message || T('studio.send_failed'), 'error');
        } finally {
            sending = false;
            sendBtn.disabled = false;
            sendBtn.textContent = T('studio.send');
        }
    }
    sendBtn.addEventListener('click', sendStudio);

    document.addEventListener('keydown', function (event) {
        if (studio.hidden) return;
        /* The bottom danmaku composer can be opened on top of the studio.
           Escape must close that modal first and leave the editor (and its
           draft) open; the composer handler consumes the key. */
        if (window.WatchMobileTabs && typeof window.WatchMobileTabs.isComposerOpen === 'function'
            && window.WatchMobileTabs.isComposerOpen()) return;
        if (event.key === 'Escape') {
            event.preventDefault();
            exitAdvanced(true, false);
        }
    });

    initDraft();
    updateSideTabState('list');
    syncStudioTabInk();
    renderDanmakuList();
    syncDanmakuSideHeight();
    if (playerWrap && typeof ResizeObserver !== 'undefined') {
        new ResizeObserver(function () {
            syncDanmakuSideHeight();
            syncTabInks();
            if (!studio.hidden && activeTab === 'visual' && !previewing && !editPreviewSuppressed) {
                renderStudioPreview();
            }
        }).observe(playerWrap);
    }
    window.addEventListener('resize', function () {
        syncDanmakuSideHeight();
        syncTabInks();
    });
})();
