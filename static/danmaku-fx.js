/* DanmakuFX: safe BAS text-script interpreter + native advanced keyframe model.
 * Pure computation (no DOM, no eval/Function). Browser global: DanmakuFX.
 * Node: require('./danmaku-fx.js').
 */
(function (root, factory) {
    if (typeof module === 'object' && module.exports) module.exports = factory();
    else root.DanmakuFX = factory();
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
    'use strict';

    var LIMITS = {
        BAS_MAX_LENGTH: 32768,
        BAS_MAX_OBJECTS: 24,
        BAS_MAX_SET_BLOCKS: 160,
        BAS_MAX_CONTENT: 1000,
        ADV_MAX_CONTENT: 64000,
        ADV_MAX_KEYFRAMES: 12,
        ADV_MIN_DURATION: 0.2,
        ADV_MAX_DURATION: 60
    };
    var NATIVE_EASINGS = { linear: true, easeIn: true, easeOut: true, easeInOut: true };
    var EASE_ALIASES = {
        linear: 'linear', easein: 'easeIn', 'ease-in': 'easeIn', ease: 'easeInOut',
        easeout: 'easeOut', 'ease-out': 'easeOut', easeinout: 'easeInOut', 'ease-in-out': 'easeInOut'
    };
    var BAS_DEFAULTS = {
        content: '请输入内容', x: 0, y: 0, z: 0, rotateX: 0, rotateY: 0, rotateZ: 0,
        scale: 1, opacity: 1, color: '#ffffff', fontSize: 25 / 1280,
        fontFamily: 'monospace', bold: true, textShadow: true, strokeWidth: 0,
        strokeColor: '#ffffff', zIndex: 0, anchorX: 0, anchorY: 0
    };
    var DEFAULT_STATE = {
        content: '请输入内容', x: 0.5, y: 0.5, z: 0, rotateX: 0, rotateY: 0, rotateZ: 0,
        scale: 1, opacity: 1, color: '#ffffff', fontSize: 25 / 1280,
        fontFamily: 'monospace', bold: true, textShadow: true, strokeWidth: 0,
        strokeColor: '#ffffff', zIndex: 0, anchorX: 0, anchorY: 0
    };
    var RESERVED_NAMES = {
        __proto__: true, prototype: true, constructor: true, hasOwnProperty: true,
        toString: true, valueOf: true
    };
    var SAFE_NAME_RE = /^[A-Za-z_][A-Za-z0-9_-]{0,39}$/;
    var SAFE_FONT_RE = /^[\p{L}\p{N} _,-]{1,60}$/u;
    var NATIVE_FONTS = {
        '': true, 'monospace': true, 'sans-serif': true, 'Arial': true, 'Segoe UI': true, 'Microsoft YaHei': true,
        'SimSun': true, 'KaiTi': true, 'Consolas': true, 'Georgia': true
    };

    function AdvancedEffectError(message, errors) {
        this.name = 'AdvancedEffectError';
        this.message = message || 'Invalid native advanced effect';
        this.errors = errors || [];
        if (Error.captureStackTrace) Error.captureStackTrace(this, AdvancedEffectError);
    }
    AdvancedEffectError.prototype = Object.create(Error.prototype);
    AdvancedEffectError.prototype.constructor = AdvancedEffectError;

    function BASError(message, extra) {
        extra = extra || {};
        this.name = 'BASError';
        this.code = extra.code || 'BAS_SYNTAX';
        this.line = extra.line || 0;
        this.column = extra.column || 0;
        this.message = message + (this.line ? ' (line ' + this.line + ', column ' + this.column + ')' : '');
        if (Error.captureStackTrace) Error.captureStackTrace(this, BASError);
    }
    BASError.prototype = Object.create(Error.prototype);
    BASError.prototype.constructor = BASError;

    function easing(kind, t) {
        if (t <= 0) return 0;
        if (t >= 1) return 1;
        if (kind === 'easeIn') return t * t * t;
        if (kind === 'easeOut') { var p = 1 - t; return 1 - p * p * p; }
        if (kind === 'easeInOut') return t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
        return t;
    }
    function resolveBasEase(name, warnings) {
        var raw = String(name == null ? 'linear' : name).trim();
        var got = EASE_ALIASES[raw.toLowerCase()];
        if (got) return got;
        warnings.push({ code: 'UNKNOWN_EASING', message: 'Unknown easing "' + raw + '"; using linear' });
        return 'linear';
    }
    function isFiniteNumber(v) { return typeof v === 'number' && isFinite(v); }
    function clampNumber(v, lo, hi) { return Math.max(lo, Math.min(hi, v)); }
    function roundNumber(v) { return Math.round(v * 100000) / 100000; }
    function padHex(n) { var s = Math.round(clampNumber(n, 0, 255)).toString(16); return s.length < 2 ? '0' + s : s; }
    function normalizeHex(value) {
        if (typeof value !== 'string') return null;
        var s = value.trim().toLowerCase();
        if (/^0x[0-9a-f]{1,6}$/.test(s)) {
            var n = parseInt(s.slice(2), 16);
            return '#' + ('000000' + n.toString(16)).slice(-6);
        }
        if (/^[0-9a-f]{6}$/.test(s)) return '#' + s;
        if (/^#[0-9a-f]{6}$/.test(s)) return s;
        return null;
    }
    function hexToRgb(hex) {
        var h = normalizeHex(hex) || '#000000';
        return [parseInt(h.slice(1, 3), 16), parseInt(h.slice(3, 5), 16), parseInt(h.slice(5, 7), 16)];
    }
    function rgbToHex(r, g, b) { return '#' + padHex(r) + padHex(g) + padHex(b); }
    function mixColor(a, b, u) {
        var ca = hexToRgb(a), cb = hexToRgb(b);
        return rgbToHex(ca[0] + (cb[0] - ca[0]) * u, ca[1] + (cb[1] - ca[1]) * u, ca[2] + (cb[2] - ca[2]) * u);
    }
    function cloneState(s) {
        return {
            content: s.content, x: s.x, y: s.y, z: s.z,
            rotateX: s.rotateX, rotateY: s.rotateY, rotateZ: s.rotateZ,
            scale: s.scale, opacity: s.opacity, color: s.color, fontSize: s.fontSize,
            fontFamily: s.fontFamily, bold: s.bold, textShadow: s.textShadow,
            strokeWidth: s.strokeWidth, strokeColor: s.strokeColor, zIndex: s.zIndex,
            anchorX: s.anchorX, anchorY: s.anchorY
        };
    }
    function outputState(s, fromNative) {
        return {
            content: s.content, x: s.x, y: s.y, z: s.z,
            rotateX: s.rotateX, rotateY: s.rotateY, rotateZ: s.rotateZ,
            scale: s.scale, opacity: s.opacity, color: normalizeHex(s.color) || '#ffffff',
            fontSize: s.fontSize, fontFamily: s.fontFamily,
            bold: !!s.bold, textShadow: !!s.textShadow,
            strokeWidth: s.strokeWidth, strokeColor: normalizeHex(s.strokeColor) || '#ffffff',
            zIndex: Math.round(s.zIndex), anchorX: s.anchorX, anchorY: s.anchorY,
            fromNative: !!fromNative
        };
    }

    // ------------------------------------------------------------------ native
    function validateAdvanced(effect) {
        var errors = [], warnings = [];
        function add(path, code, message) { errors.push({ path: path, code: code, message: message }); }
        function checkNumber(v, min, max, path, label, def) {
            if (v === undefined) return def;
            if (!isFiniteNumber(v)) { add(path || label, 'INVALID_NUMBER', label + ' must be a finite number'); return def; }
            if (min !== null && v < min || max !== null && v > max) {
                add(path || label, 'OUT_OF_RANGE', label + ' must be within ' + min + '..' + max); return def;
            }
            return v;
        }
        function field(name, def, min, max, path) {
            return checkNumber(effect[name], min, max, path || name, name, def);
        }
        if (!effect || typeof effect !== 'object' || Array.isArray(effect)) {
            add('', 'INVALID_EFFECT', 'effect must be an object');
            return { ok: false, errors: errors, warnings: warnings, value: null };
        }
        var value = {
            template: 'text', content: '请输入内容', font_size: 25 / 1280 * 100, font_family: 'monospace',
            bold: true, text_shadow: true, stroke_width: 0, stroke_color: '#ffffff',
            // Native X/Y coordinates refer to the text's top-left corner. BAS
            // scripts keep their own explicit anchorX/anchorY semantics.
            duration: 4, easing: 'linear', z_index: 0, anchorX: 0, anchorY: 0, keyframes: []
        };
        if (effect.template !== undefined && effect.template !== 'text') add('template', 'UNSUPPORTED_TEMPLATE', 'template must be "text"');
        if (effect.content !== undefined) {
            if (typeof effect.content !== 'string') add('content', 'INVALID_CONTENT', 'content must be text');
            else {
                /* Text-drawing danmaku keep the typed line breaks and spacing:
                   only an all-whitespace content is rejected. CRLF/CR input is
                   normalized to LF so every renderer sees the same lines. */
                var content = effect.content.replace(/\r\n?/g, '\n');
                if (!content.trim() || Array.from(content).length > LIMITS.ADV_MAX_CONTENT) add('content', 'INVALID_CONTENT', 'content must be 1-' + LIMITS.ADV_MAX_CONTENT + ' characters');
                else value.content = content;
            }
        }
        // 0.1% of the stage width lets a 200-character single line shrink to
        // fit inside the video; the upper bound is unchanged.
        value.font_size = field('font_size', value.font_size, 0.1, 40, 'font_size');
        if (effect.font_family !== undefined) {
            if (typeof effect.font_family !== 'string' || !NATIVE_FONTS[effect.font_family]) add('font_family', 'UNSUPPORTED_FONT', 'unsupported font_family');
            else value.font_family = effect.font_family || 'monospace';
        }
        if (effect.bold !== undefined) {
            if (typeof effect.bold !== 'boolean') add('bold', 'INVALID_BOOLEAN', 'bold must be boolean');
            else value.bold = effect.bold;
        }
        if (effect.text_shadow !== undefined) {
            if (typeof effect.text_shadow !== 'boolean') add('text_shadow', 'INVALID_BOOLEAN', 'text_shadow must be boolean');
            else value.text_shadow = effect.text_shadow;
        }
        value.stroke_width = field('stroke_width', 0, 0, 3, 'stroke_width');
        if (effect.stroke_color !== undefined) {
            var sc = normalizeHex(effect.stroke_color);
            if (!sc) add('stroke_color', 'INVALID_COLOR', 'stroke_color must be #rrggbb');
            else value.stroke_color = sc;
        }
        if (effect.duration === undefined) add('duration', 'MISSING_DURATION', 'duration is required');
        else if (!isFiniteNumber(effect.duration)) add('duration', 'INVALID_NUMBER', 'duration must be finite');
        else if (effect.duration < LIMITS.ADV_MIN_DURATION || effect.duration > LIMITS.ADV_MAX_DURATION) add('duration', 'OUT_OF_RANGE', 'duration must be 0.2-60 seconds');
        else value.duration = effect.duration;
        if (effect.easing !== undefined) {
            if (!NATIVE_EASINGS[effect.easing]) add('easing', 'UNSUPPORTED_EASING', 'unsupported easing');
            else value.easing = effect.easing;
        }
        if (effect.z_index !== undefined) {
            if (!Number.isInteger(effect.z_index) || effect.z_index < -100 || effect.z_index > 100) add('z_index', 'OUT_OF_RANGE', 'z_index must be an integer -100..100');
            else value.z_index = effect.z_index;
        }
        var ax = effect.anchorX !== undefined ? effect.anchorX : effect.anchor_x;
        var ay = effect.anchorY !== undefined ? effect.anchorY : effect.anchor_y;
        if (ax !== undefined) { if (isFiniteNumber(ax) && ax >= 0 && ax <= 1) value.anchorX = ax; else add('anchorX', 'OUT_OF_RANGE', 'anchorX must be 0..1'); }
        if (ay !== undefined) { if (isFiniteNumber(ay) && ay >= 0 && ay <= 1) value.anchorY = ay; else add('anchorY', 'OUT_OF_RANGE', 'anchorY must be 0..1'); }
        if (!Array.isArray(effect.keyframes)) {
            add('keyframes', 'MISSING_KEYFRAMES', 'keyframes must be an array');
            return { ok: false, errors: errors, warnings: warnings, value: null };
        }
        if (effect.keyframes.length < 2 || effect.keyframes.length > LIMITS.ADV_MAX_KEYFRAMES) {
            add('keyframes', 'INVALID_KEYFRAME_COUNT', '2-12 keyframes are required');
        }
        var lastT = -Infinity;
        effect.keyframes.forEach(function (raw, i) {
            var path = 'keyframes[' + i + ']';
            if (!raw || typeof raw !== 'object' || Array.isArray(raw)) { add(path, 'INVALID_KEYFRAME', 'keyframe must be an object'); return; }
            var k = { t: 0, x: 0, y: 0, z: 0, rx: 0, ry: 0, rz: 0, scale: 1, opacity: 1, color: '#ffffff' };
            if (!isFiniteNumber(raw.t)) add(path + '.t', 'INVALID_NUMBER', 'keyframe t is required');
            else k.t = raw.t;
            if (typeof raw.color !== 'undefined') {
                var col = normalizeHex(raw.color);
                if (!col) add(path + '.color', 'INVALID_COLOR', 'keyframe color must be #rrggbb'); else k.color = col;
            }
            k.x = checkNumber(raw.x, -1, 2, path + '.x', 'x', 0);
            k.y = checkNumber(raw.y, -1, 2, path + '.y', 'y', 0);
            k.z = checkNumber(raw.z, -2, 2, path + '.z', 'z', 0);
            k.rx = checkNumber(raw.rx, -3600, 3600, path + '.rx', 'rx', 0);
            k.ry = checkNumber(raw.ry, -3600, 3600, path + '.ry', 'ry', 0);
            k.rz = checkNumber(raw.rz, -3600, 3600, path + '.rz', 'rz', 0);
            k.scale = checkNumber(raw.scale, 0.05, 20, path + '.scale', 'scale', 1);
            k.opacity = checkNumber(raw.opacity, 0, 1, path + '.opacity', 'opacity', 1);
            if (raw.ease !== undefined && raw.ease !== '') {
                if (!NATIVE_EASINGS[raw.ease]) add(path + '.ease', 'UNSUPPORTED_EASING', 'unsupported keyframe ease');
                else k.ease = raw.ease;
            }
            if (isFiniteNumber(raw.t)) {
                if (i === 0 && Math.abs(raw.t) > 1e-6) add(path + '.t', 'FIRST_KEYFRAME_TIME', 'first keyframe must be at t=0');
                if (i > 0 && raw.t <= lastT) add(path + '.t', 'KEYFRAME_ORDER', 'keyframe times must increase');
                if (raw.t < 0 || raw.t > value.duration) add(path + '.t', 'OUT_OF_RANGE', 'keyframe time exceeds duration');
                lastT = raw.t;
            }
            value.keyframes.push(k);
        });
        if (value.keyframes.length && Math.abs(value.keyframes[value.keyframes.length - 1].t - value.duration) > 1e-3) {
            add('keyframes[last].t', 'LAST_KEYFRAME_TIME', 'last keyframe must match duration');
        }
        if (errors.length) return { ok: false, errors: errors, warnings: warnings, value: null };
        return { ok: true, errors: [], warnings: warnings, value: value };
    }

    function stateAtNative(effect, t) {
        var ks = effect.keyframes;
        var a, b, u = 0;
        if (t <= ks[0].t) { a = b = ks[0]; }
        else if (t >= ks[ks.length - 1].t) { a = b = ks[ks.length - 1]; u = 1; }
        else {
            var i = 0;
            while (i < ks.length - 2 && t > ks[i + 1].t) i++;
            a = ks[i]; b = ks[i + 1];
            u = (t - a.t) / (b.t - a.t);
        }
        var f = easing(b.ease || effect.easing, u);
        function mix(key) { return a[key] + (b[key] - a[key]) * f; }
        return outputState({
            content: effect.content, x: mix('x'), y: mix('y'), z: mix('z'),
            rotateX: mix('rx'), rotateY: mix('ry'), rotateZ: mix('rz'), scale: mix('scale'),
            opacity: mix('opacity'), color: mixColor(a.color, b.color, f),
            fontSize: effect.font_size / 100, fontFamily: effect.font_family,
            bold: effect.bold, textShadow: effect.text_shadow,
            strokeWidth: effect.stroke_width / 100, strokeColor: effect.stroke_color,
            zIndex: effect.z_index, anchorX: effect.anchorX, anchorY: effect.anchorY
        }, true);
    }
    function compileAdvanced(effect) {
        var result = validateAdvanced(effect);
        if (!result.ok) {
            var first = result.errors[0] || {};
            throw new AdvancedEffectError(first.message || 'Invalid advanced effect', result.errors);
        }
        var e = result.value;
        return {
            duration: e.duration,
            evaluate: function (t) {
                if (!isFiniteNumber(t) || t < 0 || t > e.duration) return null;
                return stateAtNative(e, t);
            }
        };
    }
    function evaluateAdvanced(effect, t) {
        return compileAdvanced(effect).evaluate(t);
    }

    // ------------------------------------------------------------------ BAS lexer
    function scanUnsigned(src, at) {
        var m = /^(?:\d+(?:\.\d+)?|\.\d+)/.exec(src.slice(at));
        if (!m) return null;
        return { value: parseFloat(m[0]), end: at + m[0].length };
    }
    function tokenizeBAS(source) {
        var tokens = [], i = 0, line = 1, col = 1, n = source.length;
        function fail(message, atLine, atCol) {
            throw new BASError(message, { code: 'BAS_SYNTAX', line: atLine || line, column: atCol || col });
        }
        function advance(to) {
            while (i < to) {
                if (source[i] === '\n') { line += 1; col = 1; } else col += 1;
                i += 1;
            }
        }
        while (i < n) {
            var ch = source[i];
            if (/\s/.test(ch)) { advance(i + 1); continue; }
            if (ch === '/' && source[i + 1] === '/') {
                var eol = source.indexOf('\n', i + 2);
                advance(eol < 0 ? n : eol);
                continue;
            }
            if (ch === '/' && source[i + 1] === '*') {
                var close = source.indexOf('*/', i + 2);
                if (close < 0) fail('Unterminated block comment');
                advance(close + 2);
                continue;
            }
            var tline = line, tcol = col;
            if (ch === '"' || ch === "'") {
                var quote = ch, out = '';
                advance(i + 1);
                var closed = false;
                while (i < n) {
                    var c = source[i];
                    if (c === '\\') {
                        if (i + 1 >= n) fail('Unterminated escape sequence', tline, tcol);
                        var esc = source[i + 1];
                        var escMap = { n: '\n', r: '\r', t: '\t', '\\': '\\', '"': '"', "'": "'" };
                        if (esc === 'u' && /^[0-9a-fA-F]{4}$/.test(source.slice(i + 2, i + 6))) {
                            out += String.fromCharCode(parseInt(source.slice(i + 2, i + 6), 16));
                            advance(i + 6);
                        } else { out += escMap[esc] !== undefined ? escMap[esc] : esc; advance(i + 2); }
                        continue;
                    }
                    if (c === quote) { advance(i + 1); closed = true; break; }
                    if (c === '\n' || c === '\r') fail('Newline in string literal', tline, tcol);
                    out += c; advance(i + 1);
                }
                if (!closed) fail('Unterminated string literal', tline, tcol);
                tokens.push({ type: 'string', value: out, line: tline, column: tcol });
                continue;
            }
            if (ch === '0' && (source[i + 1] === 'x' || source[i + 1] === 'X')) {
                var hm = /^0[xX]([0-9a-fA-F]+)/.exec(source.slice(i));
                if (!hm) fail('Invalid hex color', tline, tcol);
                var hv = parseInt(hm[1], 16);
                if (!isFinite(hv) || hv > 0xffffff) fail('Hex color must be 0x000000-0xFFFFFF', tline, tcol);
                advance(i + hm[0].length);
                tokens.push({ type: 'color', value: '#' + ('000000' + hv.toString(16)).slice(-6), line: tline, column: tcol });
                continue;
            }
            if (/[0-9]/.test(ch) || ((ch === '-' || ch === '+') && /[0-9.]/.test(source[i + 1] || '')) || (ch === '.' && /[0-9]/.test(source[i + 1] || ''))) {
                var sign = 1, start = i;
                if (ch === '-' || ch === '+') { if (ch === '-') sign = -1; advance(i + 1); ch = source[i]; }
                var num = scanUnsigned(source, i);
                if (!num) fail('Invalid number', tline, tcol);
                var endNum = num.end;
                var total = 0, hasUnit = false, cursor = endNum;
                if (sign > 0) {
                    while (true) {
                        var um = /^(ms|h|m|s)/.exec(source.slice(cursor));
                        if (!um) break;
                        var unit = um[1];
                        total += unit === 'h' ? num.value * 3600 : unit === 'm' ? num.value * 60 : unit === 's' ? num.value : num.value / 1000;
                        hasUnit = true;
                        cursor += unit.length;
                        var nextNum = scanUnsigned(source, cursor);
                        if (!nextNum) break;
                        num = nextNum; cursor = nextNum.end;
                    }
                }
                if (hasUnit) {
                    advance(cursor);
                    tokens.push({ type: 'time', value: total, line: tline, column: tcol });
                    continue;
                }
                if (source[endNum] === '%') {
                    advance(endNum + 1);
                    tokens.push({ type: 'percent', value: sign * num.value, line: tline, column: tcol });
                    continue;
                }
                advance(endNum);
                tokens.push({ type: 'number', value: sign * num.value, line: tline, column: tcol });
                continue;
            }
            if (/[A-Za-z_]/.test(ch)) {
                var wm = /^[A-Za-z_][A-Za-z0-9_-]*/.exec(source.slice(i));
                advance(i + wm[0].length);
                tokens.push({ type: 'word', value: wm[0], line: tline, column: tcol });
                continue;
            }
            if ('{}()[]=,;'.indexOf(ch) >= 0) {
                advance(i + 1);
                if (ch !== ';') tokens.push({ type: 'punct', value: ch, line: tline, column: tcol });
                continue;
            }
            fail('Unexpected character "' + ch + '"', tline, tcol);
        }
        return tokens;
    }

    // ------------------------------------------------------------------ BAS parser
    function Parser(tokens, warnings) {
        this.tokens = tokens; this.pos = 0; this.warnings = warnings;
    }
    Parser.prototype.peek = function (offset) { return this.tokens[this.pos + (offset || 0)]; };
    Parser.prototype.next = function (what) {
        var tok = this.peek();
        if (!tok) throw new BASError('Unexpected end of script' + (what ? '; expected ' + what : ''), { code: 'BAS_SYNTAX' });
        this.pos += 1;
        return tok;
    };
    Parser.prototype.isPunct = function (ch) { var t = this.peek(); return t && t.type === 'punct' && t.value === ch; };
    Parser.prototype.expectPunct = function (ch) {
        var t = this.next('"' + ch + '"');
        if (t.type !== 'punct' || t.value !== ch) throw new BASError('Expected "' + ch + '"', { line: t.line, column: t.column });
        return t;
    };
    Parser.prototype.isWord = function (w) { var t = this.peek(); return t && t.type === 'word' && t.value === w; };
    Parser.prototype.expectWord = function (w) {
        var t = this.next(w);
        if (t.type !== 'word' || (w && t.value !== w)) throw new BASError('Expected ' + (w || 'identifier'), { line: t.line, column: t.column });
        return t;
    };
    Parser.prototype.expectName = function () {
        var t = this.next('object name');
        if (t.type !== 'word' || !SAFE_NAME_RE.test(t.value) || RESERVED_NAMES[t.value]) {
            throw new BASError('Invalid or reserved object name "' + (t.value || '') + '"', { line: t.line, column: t.column });
        }
        return t.value;
    };
    Parser.prototype.parseValue = function () {
        var t = this.next('value');
        if (t.type === 'string' || t.type === 'number' || t.type === 'percent' || t.type === 'time' || t.type === 'color') return t;
        if (t.type === 'word' && (t.value === 'true' || t.value === 'false')) return { type: 'bool', value: t.value === 'true', line: t.line, column: t.column };
        throw new BASError('Expected a literal value', { line: t.line, column: t.column });
    };
    Parser.prototype.parseDuration = function (what) {
        var t = this.next(what || 'duration');
        if (t.type !== 'time' && t.type !== 'number') throw new BASError('Expected a time (for example 2s or 500ms)', { line: t.line, column: t.column });
        if (!isFinite(t.value) || t.value < 0 || t.value > 3600) throw new BASError('Time must be 0..3600 seconds', { line: t.line, column: t.column });
        return t.value;
    };
    Parser.prototype.parseSet = function () {
        var setTok = this.expectWord('set');
        var name = this.expectName();
        this.expectPunct('{');
        var assigns = [];
        while (!this.isPunct('}')) {
            var propTok = this.expectWord();
            this.expectPunct('=');
            var val = this.parseValue();
            assigns.push({ prop: propTok.value, value: val, line: propTok.line, column: propTok.column });
        }
        this.expectPunct('}');
        var duration = this.parseDuration('animation duration');
        var ease = 'linear';
        if (this.isPunct(',')) {
            this.next(',');
            var e = this.next('easing');
            if (e.type !== 'string' && e.type !== 'word') throw new BASError('Expected easing name after comma', { line: e.line, column: e.column });
            ease = resolveBasEase(e.value, this.warnings);
        }
        return { target: name, assigns: assigns, duration: duration, easing: ease, durationRaw: duration, order: 0 };
    };
    Parser.prototype.parseGroup = function () {
        this.expectPunct('{');
        var children = [], i = 0;
        while (!this.isPunct('}')) {
            if (!this.isWord('set')) {
                var bad = this.peek();
                throw new BASError('Only set statements are supported inside a parallel group', bad ? { line: bad.line, column: bad.column } : {});
            }
            var block = this.parseSet();
            children.push(block);
            i += 1;
            if (i > LIMITS.BAS_MAX_SET_BLOCKS) throw new BASError('Too many set blocks');
        }
        this.expectPunct('}');
        var explicit = null;
        var p = this.peek();
        if (p && (p.type === 'time' || p.type === 'number')) explicit = this.parseDuration('group duration');
        var maxChild = 0;
        children.forEach(function (c) { maxChild = Math.max(maxChild, c.duration); });
        var duration = explicit === null ? maxChild : explicit;
        return { blocks: children, duration: duration, isGroup: true };
    };
    Parser.prototype.parseChain = function (blocks) {
        var offset = 0;
        while (true) {
            var step;
            if (this.isPunct('{')) step = this.parseGroup();
            else if (this.isWord('set')) step = { blocks: [this.parseSet()], duration: 0, isGroup: false };
            else {
                var bad = this.peek();
                throw new BASError('Expected set statement', bad ? { line: bad.line, column: bad.column } : {});
            }
            if (!step.isGroup) step.duration = step.blocks[0].duration;
            step.blocks.forEach(function (b) {
                blocks.push({
                    target: b.target, assigns: b.assigns, duration: b.duration,
                    easing: b.easing, start: offset, order: blocks.length
                });
            });
            offset += step.duration;
            if (this.isWord('then')) {
                this.next('then');
                if (!this.isWord('set') && !this.isPunct('{')) {
                    var t = this.peek();
                    throw new BASError('Expected set after then', t ? { line: t.line, column: t.column } : {});
                }
                continue;
            }
            break;
        }
    };
    Parser.prototype.parse = function () {
        var defs = new Map(), blocks = [];
        while (this.pos < this.tokens.length) {
            if (this.isWord('def')) {
                var defTok = this.next('def');
                var kind = this.expectWord().value;
                if (kind !== 'text') {
                    throw new BASError('Unsupported BAS object type "' + kind + '": only text objects are supported', { code: 'UNSUPPORTED_OBJECT', line: defTok.line, column: defTok.column });
                }
                var ntok = this.next('object name');
                if (ntok.type !== 'word' || !SAFE_NAME_RE.test(ntok.value) || RESERVED_NAMES[ntok.value]) throw new BASError('Invalid or reserved object name', { line: ntok.line, column: ntok.column });
                if (defs.has(ntok.value)) throw new BASError('Duplicate definition "' + ntok.value + '"', { line: ntok.line, column: ntok.column });
                if (defs.size >= LIMITS.BAS_MAX_OBJECTS) throw new BASError('Too many text objects (max 24)');
                this.expectPunct('{');
                var attrs = [];
                while (!this.isPunct('}')) {
                    var attrTok = this.expectWord();
                    this.expectPunct('=');
                    attrs.push({ prop: attrTok.value, value: this.parseValue(), line: attrTok.line, column: attrTok.column });
                }
                this.expectPunct('}');
                defs.set(ntok.value, attrs);
            } else if (this.isWord('set') || this.isPunct('{')) {
                this.parseChain(blocks);
            } else {
                var unexpected = this.next();
                throw new BASError('Unexpected token "' + unexpected.value + '"', { line: unexpected.line, column: unexpected.column });
            }
        }
        return buildBAS(defs, blocks, this.warnings);
    };

    function basNumeric(tok, numericPercentMode) {
        if (tok.type === 'number') return { value: tok.value, percent: false };
        if (tok.type === 'percent') return { value: tok.value, percent: true };
        return null;
    }
    function basColor(tok) {
        if (tok.type === 'color') return tok.value;
        if (tok.type === 'string' && /^#[0-9a-fA-F]{6}$/.test(tok.value)) return tok.value.toLowerCase();
        return null;
    }
    function basBool(tok) {
        if (tok.type === 'bool') return tok.value;
        if (tok.type === 'number' && (tok.value === 0 || tok.value === 1)) return tok.value === 1;
        return null;
    }
    function badBasValue(prop, tok, msg) {
        throw new BASError(msg || ('Invalid value for ' + prop), { line: tok.line, column: tok.column });
    }
    function coerceBasProperty(prop, tok, warnings) {
        var np, color, b;
        switch (prop) {
            case 'x':
            case 'y':
            case 'z':
                np = basNumeric(tok);
                if (!np) badBasValue(prop, tok);
                var ref = prop === 'y' ? 720 : 1280;
                var nv = np.percent ? np.value / 100 : np.value / ref;
                if (!isFinite(nv) || nv < -1 || nv > 2) badBasValue(prop, tok, prop + ' is outside the safe range');
                return nv;
            case 'anchorX':
            case 'anchorY':
                np = basNumeric(tok);
                if (!np) badBasValue(prop, tok);
                var av = np.percent ? np.value / 100 : np.value;
                if (!isFinite(av) || av < 0 || av > 1) badBasValue(prop, tok, prop + ' must be within 0..1');
                return av;
            case 'fontSize':
                np = basNumeric(tok);
                if (!np) badBasValue(prop, tok);
                var fv = np.percent ? np.value / 100 : np.value / 1280;
                if (!isFinite(fv) || fv <= 0 || fv > 2) badBasValue(prop, tok, 'fontSize is outside the safe range');
                return fv;
            case 'alpha':
                np = basNumeric(tok);
                if (!np) badBasValue(prop, tok);
                var alphaVal = np.percent ? np.value / 100 : np.value;
                if (!isFinite(alphaVal) || alphaVal < 0 || alphaVal > 1) badBasValue(prop, tok, 'alpha must be 0..1');
                return alphaVal;
            case 'color':
            case 'strokeColor':
                color = basColor(tok);
                if (!color) badBasValue(prop, tok, prop + ' expects 0xRRGGBB');
                return color;
            case 'scale':
                np = basNumeric(tok);
                if (!np || np.percent || !isFinite(np.value) || np.value < 0.05 || np.value > 20) badBasValue(prop, tok, 'scale must be 0.05..20');
                return np.value;
            case 'rotateX':
            case 'rotateY':
            case 'rotateZ':
                np = basNumeric(tok);
                if (!np || np.percent || !isFinite(np.value) || np.value < -3600 || np.value > 3600) badBasValue(prop, tok, prop + ' must be within ±3600 degrees');
                return np.value;
            case 'strokeWidth':
                np = basNumeric(tok);
                if (!np) badBasValue(prop, tok);
                var sw = np.percent ? np.value / 100 : np.value / 1280;
                if (!isFinite(sw) || sw < 0 || sw > 0.2) badBasValue(prop, tok, 'strokeWidth is outside the safe range');
                return sw;
            case 'zIndex':
                np = basNumeric(tok);
                if (!np || np.percent || !Number.isInteger(np.value) || np.value < -100 || np.value > 100) badBasValue(prop, tok, 'zIndex must be an integer -100..100');
                return np.value;
            case 'content':
                if (tok.type !== 'string') badBasValue(prop, tok, 'content must be a string literal');
                if (tok.value.length > LIMITS.BAS_MAX_CONTENT) badBasValue(prop, tok, 'content is too long');
                return tok.value;
            case 'fontFamily':
                if (tok.type !== 'string') badBasValue(prop, tok, 'fontFamily is not a safe font name');
                var family = tok.value.trim();
                // An explicitly empty fontFamily means "use the default", which
                // is the fixed-width monospace drawing face. Only non-empty
                // names go through the safety check.
                if (family && (!SAFE_FONT_RE.test(family) || /url\(|expression|;|["'\\]/i.test(tok.value))) badBasValue(prop, tok, 'fontFamily is not a safe font name');
                return family || 'monospace';
            case 'bold':
            case 'textShadow':
                b = basBool(tok);
                if (b === null) badBasValue(prop, tok, prop + ' expects 0, 1, true or false');
                return b;
            case 'duration':
                if (tok.type !== 'time' && tok.type !== 'number') badBasValue(prop, tok, 'duration expects a time');
                if (!isFinite(tok.value) || tok.value <= 0 || tok.value > 3600) badBasValue(prop, tok, 'duration must be >0 and <=3600 seconds');
                return tok.value;
            default:
                return undefined;
        }
    }
    var BAS_ANIM = { x: 'x', y: 'y', alpha: 'opacity', color: 'color', scale: 'scale', rotateX: 'rotateX', rotateY: 'rotateY', rotateZ: 'rotateZ' };
    var BAS_STEP = { content: 'content', fontSize: 'fontSize' };
    function buildBAS(defs, blocks, warnings) {
        var baseStates = new Map();
        var declaredDuration = new Map();
        defs.forEach(function (attrs, name) {
            var s = cloneState(BAS_DEFAULTS);
            attrs.forEach(function (a) {
                if (a.prop === 'parent') throw new BASError('parent nesting is not supported', { code: 'UNSUPPORTED_PARENT', line: a.line, column: a.column });
                if (a.prop === 'duration') { declaredDuration.set(name, coerceBasProperty('duration', a.value, warnings)); return; }
                if (a.prop === 'zIndex' || a.prop === 'fontFamily' || a.prop === 'fontSize' || a.prop === 'strokeColor' || a.prop === 'strokeWidth' || a.prop === 'bold' || a.prop === 'textShadow' || a.prop === 'content' || a.prop === 'x' || a.prop === 'y' || a.prop === 'anchorX' || a.prop === 'anchorY' || a.prop === 'color' || a.prop === 'scale' || a.prop === 'rotateX' || a.prop === 'rotateY' || a.prop === 'rotateZ' || a.prop === 'alpha') {
                    if (a.prop === 'alpha') { s.opacity = coerceBasProperty('alpha', a.value, warnings); return; }
                    var converted = coerceBasProperty(a.prop, a.value, warnings);
                    if (converted !== undefined) s[a.prop] = converted;
                } else {
                    warnings.push({ code: 'UNKNOWN_ATTRIBUTE', message: 'Unknown BAS attribute "' + a.prop + '" was ignored', name: name, line: a.line });
                }
            });
            baseStates.set(name, s);
        });
        blocks.forEach(function (b) {
            if (!defs.has(b.target)) throw new BASError('set references undefined object "' + b.target + '"', { line: 0 });
        });
        var objects = [];
        defs.forEach(function (attrs, name) {
            var base = baseStates.get(name);
            var mine = blocks.filter(function (b) { return b.target === name; });
            var anim = { x: [], y: [], opacity: [], color: [], scale: [], rotateX: [], rotateY: [], rotateZ: [] };
            var steps = { content: [], fontSize: [] };
            var maxEnd = 0;
            mine.sort(function (a, b) { return a.start - b.start || a.order - b.order; }).forEach(function (block) {
                var end = block.start + block.duration;
                maxEnd = Math.max(maxEnd, end);
                block.assigns.forEach(function (a) {
                    if (a.prop === 'parent') throw new BASError('parent nesting is not supported', { code: 'UNSUPPORTED_PARENT', line: a.line, column: a.column });
                    if (BAS_ANIM[a.prop]) {
                        var prop = BAS_ANIM[a.prop];
                        var target = coerceBasProperty(a.prop, a.value, warnings);
                        var from = evalSegments(base[prop], anim[prop], block.start);
                        anim[prop].push({
                            start: block.start, end: end, from: from, to: target, color: a.prop === 'color',
                            ease: block.easing, order: block.order
                        });
                    } else if (BAS_STEP[a.prop]) {
                        var p2 = BAS_STEP[a.prop];
                        var val = coerceBasProperty(a.prop, a.value, warnings);
                        steps[p2].push({ start: block.start, end: end, value: val, order: block.order });
                    } else {
                        warnings.push({ code: 'UNSUPPORTED_ANIMATION_PROPERTY', message: 'Property "' + a.prop + '" cannot be changed by set and was ignored', name: name, line: a.line });
                    }
                });
            });
            Object.keys(anim).forEach(function (prop) {
                anim[prop].sort(function (a, b) { return a.start - b.start || a.order - b.order; });
            });
            Object.keys(steps).forEach(function (prop) {
                steps[prop].sort(function (a, b) { return a.start - b.start || a.order - b.order; });
            });
            var duration = declaredDuration.has(name) ? declaredDuration.get(name) : (maxEnd > 0 ? maxEnd : 4);
            var fixed = {
                content: base.content, x: base.x, y: base.y, z: 0, rotateX: base.rotateX,
                rotateY: base.rotateY, rotateZ: base.rotateZ, scale: base.scale, opacity: base.opacity,
                color: base.color, fontSize: base.fontSize, fontFamily: base.fontFamily, bold: base.bold,
                textShadow: base.textShadow, strokeWidth: base.strokeWidth, strokeColor: base.strokeColor,
                zIndex: base.zIndex, anchorX: base.anchorX, anchorY: base.anchorY
            };
            objects.push({
                name: name, start: 0, duration: duration,
                evaluate: function (t) {
                    if (!isFiniteNumber(t) || t < 0 || t > duration) return null;
                    var s = cloneState(fixed);
                    Object.keys(anim).forEach(function (prop) {
                        s[prop] = evalSegments(base[prop], anim[prop], t);
                    });
                    Object.keys(steps).forEach(function (prop) {
                        var v = base[prop];
                        steps[prop].forEach(function (step) {
                            if (t >= step.end) v = step.value;
                        });
                        s[prop] = v;
                    });
                    return outputState(s, false);
                }
            });
        });
        return { objects: objects, warnings: warnings };
    }
    function evalSegments(base, segments, t) {
        var value = base;
        for (var i = 0; i < segments.length; i++) {
            var seg = segments[i];
            if (t < seg.start) break;
            if (seg.end <= seg.start || t >= seg.end) { value = seg.to; continue; }
            var u = (t - seg.start) / (seg.end - seg.start);
            var f = easing(seg.ease, u);
            value = seg.color ? mixColor(seg.from, seg.to, f) : seg.from + (seg.to - seg.from) * f;
        }
        return value;
    }
    function parseBAS(source) {
        if (typeof source !== 'string') throw new BASError('BAS script must be text', { code: 'BAS_TYPE' });
        source = source.replace(/^\uFEFF/, '');
        if (source.length > LIMITS.BAS_MAX_LENGTH) throw new BASError('BAS script is too large (max 32 KB)', { code: 'BAS_TOO_LARGE' });
        var warnings = [];
        var tokens = tokenizeBAS(source);
        if (!tokens.length) throw new BASError('BAS script is empty', { code: 'BAS_EMPTY' });
        var parser = new Parser(tokens, warnings);
        return parser.parse();
    }

    return {
        LIMITS: LIMITS,
        EASINGS: NATIVE_EASINGS,
        DEFAULT_STATE: DEFAULT_STATE,
        BASError: BASError,
        AdvancedEffectError: AdvancedEffectError,
        validateAdvanced: validateAdvanced,
        compileAdvanced: compileAdvanced,
        evaluateAdvanced: evaluateAdvanced,
        parseBAS: parseBAS,
        _internal: { tokenizeBAS: tokenizeBAS, easing: easing, normalizeHex: normalizeHex, mixColor: mixColor }
    };
});
