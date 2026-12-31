/* OfflineDanmaku renders a cached danmaku snapshot over the offline player.
   It mirrors the player's normal/top/bottom and advanced/BAS behavior and reads
   the same per-browser display settings. It has no network dependency; the
   offline shell injects this file together with danmaku-fx.js. */
(function (root) {
    'use strict';

    var SETTINGS_KEY = 'mikufans.danmakuSettings.v1';
    var DEFAULTS = {
        showScroll: true, showTop: true, showBottom: true, showAdvanced: true,
        opacity: 100, fontSize: 100, speed: 100, blockedWords: '',
        blockAdvanced: true, blockNormal: true
    };

    function normalizeSettings(raw) {
        var out = {};
        Object.keys(DEFAULTS).forEach(function (key) { out[key] = DEFAULTS[key]; });
        if (!raw || typeof raw !== 'object') return out;
        ['showScroll', 'showTop', 'showBottom', 'showAdvanced', 'blockAdvanced', 'blockNormal'].forEach(function (key) {
            if (typeof raw[key] === 'boolean') out[key] = raw[key];
        });
        ['opacity', 'fontSize', 'speed'].forEach(function (key) {
            var value = Number(raw[key]);
            if (isFinite(value)) out[key] = Math.max(key === 'opacity' ? 0 : 25, Math.min(key === 'opacity' ? 100 : 300, Math.round(value)));
        });
        if (Array.isArray(raw.blockedWords)) out.blockedWords = raw.blockedWords.join('\n').slice(0, 2000);
        else if (typeof raw.blockedWords === 'string') out.blockedWords = raw.blockedWords.slice(0, 2000);
        return out;
    }

    function loadSettings() {
        try {
            var raw = window.localStorage.getItem(SETTINGS_KEY);
            return normalizeSettings(raw ? JSON.parse(raw) : null);
        } catch (err) {
            return normalizeSettings(null);
        }
    }

    function parseBlockedWords(text) {
        var seen = {};
        return String(text || '').split(/[\n,，;；]+/).map(function (word) {
            return word.trim().toLowerCase();
        }).filter(function (word) {
            if (!word || seen[word]) return false;
            seen[word] = true;
            return true;
        });
    }

    function create(video, layer) {
        if (!video || !layer) return null;
        var settings = loadSettings();
        var blockedWords = parseBlockedWords(settings.blockedWords);
        var items = [];
        var active = new Map();
        var basCache = new Map();
        var SCROLL_LANE_H = 36, LANE_GAP = 24, FIXED_HOLD = 4, FIXED_LANE_H = 40;
        var scrollLaneLast = [];
        var topLineBusy = [];
        var bottomLineBusy = [];
        var lastRenderT = -1;
        var lastUpdateT = -1;
        var layerScale = 1;
        var raf = 0;
        var enabled = true;
        var resizeFrame = 0;

        layer.style.opacity = String(settings.opacity / 100);

        function fontScale() { return settings.fontSize / 100; }
        function speedFactor() { return settings.speed / 100; }
        function layerFontScale() { return fontScale() * layerScale; }
        function updateLayerScale() {
            var width = layer.clientWidth || 0;
            layerScale = width > 0 ? Math.max(0.62, Math.min(1, width / 760)) : 1;
        }
        function fontSizePx(size) {
            var base = size === 's' ? 17 : (size === 'l' ? 28 : 22);
            return base * layerFontScale();
        }
        function scrollSpeed(W) {
            return Math.max(110 * layerScale, W / 8) * speedFactor();
        }
        function isAdvanced(item) {
            return item.kind === 'advanced' || item.kind === 'bas';
        }
        function basObjectsFor(item) {
            if (basCache.has(item.id)) return basCache.get(item.id);
            var objects = [];
            try {
                if (root.DanmakuFX && item.bas) objects = root.DanmakuFX.parseBAS(item.bas).objects || [];
            } catch (err) {
                objects = [];
            }
            basCache.set(item.id, objects);
            return objects;
        }
        function keywordBlocked(item) {
            if (!blockedWords.length) return false;
            var advanced = isAdvanced(item);
            if (advanced ? !settings.blockAdvanced : !settings.blockNormal) return false;
            var texts = [];
            if (item.kind === 'advanced') {
                texts = [item.content || (item.effect && item.effect.content) || ''];
            } else if (item.kind === 'bas') {
                basObjectsFor(item).forEach(function (obj) {
                    try {
                        var state = obj.evaluate(0);
                        if (state && state.content) texts.push(String(state.content));
                    } catch (err) {}
                });
                if (!texts.length) texts = [item.content || ''];
            } else {
                texts = [item.content || ''];
            }
            return texts.some(function (text) {
                var lower = String(text).toLowerCase();
                return blockedWords.some(function (word) { return lower.indexOf(word) !== -1; });
            });
        }
        function isItemVisible(item) {
            if (isAdvanced(item)) return settings.showAdvanced && !keywordBlocked(item);
            var mode = item.mode || 'scroll';
            var shown = mode === 'top' ? settings.showTop : (mode === 'bottom' ? settings.showBottom : settings.showScroll);
            return shown && !keywordBlocked(item);
        }
        function lowerBound(T) {
            var lo = 0, hi = items.length;
            while (lo < hi) {
                var mid = (lo + hi) >> 1;
                if (items[mid].time < T) lo = mid + 1; else hi = mid;
            }
            return lo;
        }
        function removeActive(id) {
            var act = active.get(id);
            if (act) {
                act.el.remove();
                active.delete(id);
            }
        }
        function clearActive() {
            active.forEach(function (act) { act.el.remove(); });
            active.clear();
            scrollLaneLast = [];
            topLineBusy = [];
            bottomLineBusy = [];
        }
        function pickScrollLane(start, width, W) {
            var laneH = SCROLL_LANE_H * layerFontScale();
            var lanes = Math.max(2, Math.floor(layer.clientHeight / laneH));
            var speed = scrollSpeed(W);
            for (var i = 0; i < lanes; i++) {
                var last = scrollLaneLast[i];
                if (!last) {
                    scrollLaneLast[i] = { start: start, width: width };
                    return i;
                }
                var tailX = W - (start - last.start) * speed + last.width;
                if (tailX <= W - LANE_GAP) {
                    scrollLaneLast[i] = { start: start, width: width };
                    return i;
                }
            }
            var lane = Math.floor(Math.random() * lanes);
            scrollLaneLast[lane] = { start: start, width: width };
            return lane;
        }
        function pickFixedLine(mode, start, hold) {
            var arr = mode === 'top' ? topLineBusy : bottomLineBusy;
            var lines = Math.max(2, Math.floor(layer.clientHeight * 0.45 / (FIXED_LANE_H * layerFontScale())));
            for (var i = 0; i < lines; i++) {
                if (!arr[i] || arr[i] <= start) {
                    arr[i] = start + hold;
                    return i;
                }
            }
            var best = 0;
            for (var j = 1; j < lines; j++) if (arr[j] < arr[best]) best = j;
            arr[best] = start + hold;
            return best;
        }
        function applyState(el, state, W, H) {
            if (!el || !state) return;
            var ax = Number.isFinite(state.anchorX) ? state.anchorX : 0;
            var ay = Number.isFinite(state.anchorY) ? state.anchorY : 0;
            if (el.textContent !== (state.content || '')) el.textContent = state.content || '';
            el.style.fontSize = (state.fontSize * W) + 'px';
            var requestedFont = state.fontFamily || 'monospace';
            var fixedFont = requestedFont === 'monospace' || requestedFont === 'sans-serif' || requestedFont === 'Consolas';
            el.style.fontFamily = fixedFont ? 'Consolas, "Cascadia Mono", "Courier New", monospace' : requestedFont;
            el.style.fontVariantLigatures = 'none';
            el.style.fontKerning = 'none';
            el.style.fontWeight = state.bold ? '700' : '400';
            el.style.color = state.color || '#ffffff';
            el.style.opacity = String(state.opacity == null ? 1 : state.opacity);
            el.style.textShadow = state.textShadow ? '1px 1px 2px rgba(0,0,0,.95), 0 0 6px rgba(0,0,0,.65)' : 'none';
            var strokePx = (state.strokeWidth || 0) * W;
            el.style.webkitTextStroke = strokePx > 0.15 ? (strokePx + 'px ' + (state.strokeColor || '#000000')) : '0px transparent';
            el.style.setProperty('paint-order', 'stroke fill');
            el.style.zIndex = String(state.zIndex || 0);
            el.style.left = (state.x * W) + 'px';
            el.style.top = (state.y * H) + 'px';
            el.style.transformOrigin = (ax * 100) + '% ' + (ay * 100) + '%';
            var zPx = (state.z || 0) * W;
            var perspective = Math.max(500, W * 1.1);
            el.style.transform = 'translate(' + (-ax * 100) + '%, ' + (-ay * 100) + '%) perspective(' + perspective + 'px)'
                + ' translate3d(' + zPx.toFixed(2) + 'px, 0px, 0px)'
                + ' rotateX(' + state.rotateX + 'deg) rotateY(' + state.rotateY + 'deg) rotateZ(' + state.rotateZ + 'deg)'
                + ' scale(' + state.scale + ')';
            el.style.visibility = 'visible';
        }
        function spawnAdvanced(item, T) {
            var key = 'a' + item.id;
            if (active.has(key) || !item.effect || !root.DanmakuFX) return;
            var start = Number(item.time) || 0;
            var duration = Number(item.effect.duration) || 0;
            if (duration <= 0 || T < start || T > start + duration) return;
            var el = document.createElement('span');
            el.className = 'danmaku-item danmaku-pro';
            layer.appendChild(el);
            var act = {
                el: el, mode: 'fx', start: start, end: start + duration,
                render: function (now) {
                    var state = null;
                    try { state = root.DanmakuFX.evaluateAdvanced(item.effect, now - start); } catch (err) { return; }
                    if (!state) {
                        el.style.visibility = 'hidden';
                        return;
                    }
                    applyState(el, state, layer.clientWidth, layer.clientHeight);
                }
            };
            active.set(key, act);
            act.render(T);
        }
        function spawnBas(item, T) {
            if (!root.DanmakuFX) return;
            var base = Number(item.time) || 0;
            basObjectsFor(item).forEach(function (obj, index) {
                var key = 'b' + item.id + ':' + index;
                if (active.has(key)) return;
                var start = base + (Number(obj.start) || 0);
                var duration = Number(obj.duration) || 0;
                if (duration <= 0 || T < start || T > start + duration || typeof obj.evaluate !== 'function') return;
                var el = document.createElement('span');
                el.className = 'danmaku-item danmaku-pro';
                layer.appendChild(el);
                var act = {
                    el: el, mode: 'fx', start: start, end: start + duration,
                    render: function (now) {
                        var state = null;
                        try { state = obj.evaluate(now - start); } catch (err) { return; }
                        if (!state) {
                            el.style.visibility = 'hidden';
                            return;
                        }
                        applyState(el, state, layer.clientWidth, layer.clientHeight);
                    }
                };
                active.set(key, act);
                act.render(T);
            });
        }
        function spawn(item, T) {
            if (!isItemVisible(item)) return;
            if (item.kind === 'advanced') {
                spawnAdvanced(item, T);
                return;
            }
            if (item.kind === 'bas') {
                spawnBas(item, T);
                return;
            }
            if (active.has(item.id)) return;
            var W = layer.clientWidth;
            if (W <= 0) return;
            var mode = item.mode || 'scroll';
            var start = Number(item.time) || 0;
            if (mode === 'scroll') {
                var el = document.createElement('span');
                el.className = 'danmaku-item';
                el.textContent = item.content || '';
                el.style.color = item.color || '#ffffff';
                el.style.fontSize = fontSizePx(item.size) + 'px';
                layer.appendChild(el);
                var width = el.offsetWidth;
                var speed = scrollSpeed(W);
                if ((T - start) * speed >= W + width) {
                    el.remove();
                    return;
                }
                var lane = pickScrollLane(start, width, W);
                el.style.top = (lane * SCROLL_LANE_H * layerFontScale() + 8 * layerScale) + 'px';
                el.style.transform = 'translateX(' + Math.round(W - (T - start) * speed) + 'px)';
                active.set(item.id, { el: el, mode: 'scroll', start: start, speed: speed, width: width, hold: 0 });
            } else {
                var hold = FIXED_HOLD / speedFactor();
                if (T >= start + hold) return;
                var fixedEl = document.createElement('span');
                fixedEl.className = 'danmaku-item danmaku-fixed';
                fixedEl.textContent = item.content || '';
                fixedEl.style.color = item.color || '#ffffff';
                fixedEl.style.fontSize = fontSizePx(item.size) + 'px';
                var fixedH = FIXED_LANE_H * layerFontScale();
                var line = pickFixedLine(mode, start, hold);
                if (mode === 'top') fixedEl.style.top = (line * fixedH + 6 * layerScale) + 'px';
                else fixedEl.style.bottom = (line * fixedH + 50 * layerScale) + 'px';
                layer.appendChild(fixedEl);
                active.set(item.id, { el: fixedEl, mode: mode, start: start, speed: 0, width: 0, hold: hold });
            }
        }
        function updateActive(T) {
            var W = layer.clientWidth;
            active.forEach(function (act, id) {
                if (act.mode === 'fx') {
                    if (T >= act.end) {
                        removeActive(id);
                        return;
                    }
                    if (T >= act.start) act.render(T);
                    return;
                }
                if (act.mode === 'scroll') {
                    var x = W - (T - act.start) * act.speed;
                    if (x + act.width < -30) {
                        removeActive(id);
                        return;
                    }
                    act.el.style.transform = 'translateX(' + Math.round(x) + 'px)';
                } else if (T >= act.start + act.hold) {
                    removeActive(id);
                }
            });
        }
        function spawnRange(from, to) {
            for (var i = lowerBound(from + 1e-6); i < items.length && items[i].time <= to; i++) {
                spawn(items[i], to);
            }
        }
        function rebuildAt(T) {
            clearActive();
            updateLayerScale();
            var W = layer.clientWidth;
            if (W <= 0) {
                lastRenderT = T;
                lastUpdateT = -1;
                return;
            }
            var longest = FIXED_HOLD / speedFactor();
            items.forEach(function (item) {
                if (item.kind === 'advanced' && item.effect) {
                    longest = Math.max(longest, Number(item.effect.duration) || 0);
                } else if (item.kind === 'bas') {
                    basObjectsFor(item).forEach(function (obj) {
                        longest = Math.max(longest, Number(obj.duration) || 0);
                    });
                }
            });
            var lookback = Math.max((W + 800) / scrollSpeed(W) + 2, longest + 0.5);
            for (var i = lowerBound(T - lookback); i < items.length && items[i].time <= T; i++) {
                spawn(items[i], T);
            }
            lastRenderT = T;
            lastUpdateT = -1;
        }
        function tick() {
            if (layer.clientWidth > 0) {
                var T = Number(video.currentTime) || 0;
                if (lastRenderT < 0 || T < lastRenderT - 0.75 || T > lastRenderT + 2) {
                    rebuildAt(T);
                } else if (T > lastRenderT) {
                    spawnRange(lastRenderT, T);
                    lastRenderT = T;
                }
                if (T !== lastUpdateT) {
                    lastUpdateT = T;
                    updateActive(T);
                }
            }
            raf = root.requestAnimationFrame(tick);
        }
        function setItems(list) {
            items = (Array.isArray(list) ? list : []).filter(function (item) {
                return item && item.id != null && isFinite(Number(item.time));
            }).map(function (item) {
                return Object.assign({}, item, { time: Number(item.time) || 0 });
            }).sort(function (a, b) { return a.time - b.time; });
            basCache.clear();
            rebuildAt(Number(video.currentTime) || 0);
        }
        function setEnabled(on) {
            enabled = !!on;
            layer.classList.toggle('is-hidden', !enabled);
        }
        function reloadSettings() {
            settings = loadSettings();
            blockedWords = parseBlockedWords(settings.blockedWords);
            layer.style.opacity = String(settings.opacity / 100);
            rebuildAt(Number(video.currentTime) || 0);
        }
        function onResize() {
            if (resizeFrame) cancelAnimationFrame(resizeFrame);
            resizeFrame = root.requestAnimationFrame(function () {
                resizeFrame = 0;
                rebuildAt(Number(video.currentTime) || 0);
            });
        }
        function destroy() {
            if (raf) cancelAnimationFrame(raf);
            if (resizeFrame) cancelAnimationFrame(resizeFrame);
            root.removeEventListener('resize', onResize);
            clearActive();
            items = [];
        }
        root.addEventListener('resize', onResize);
        if (root.ResizeObserver) {
            try { new root.ResizeObserver(onResize).observe(layer); } catch (err) {}
        }
        raf = root.requestAnimationFrame(tick);
        return {
            setItems: setItems,
            setEnabled: setEnabled,
            reloadSettings: reloadSettings,
            getCount: function () { return items.length; },
            isEnabled: function () { return enabled; },
            destroy: destroy
        };
    }

    root.OfflineDanmaku = { create: create };
})(window);
