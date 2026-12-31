const test = require('node:test');
const assert = require('node:assert/strict');
const fx = require('../static/danmaku-fx.js');

function near(actual, expected, eps = 1e-4, message) {
    assert.ok(Math.abs(actual - expected) <= eps, (message || 'value') + ': ' + actual + ' != ' + expected);
}

const nativeEffect = () => ({
    template: 'text', content: 'Hello', font_size: 8, font_family: 'sans-serif',
    bold: true, text_shadow: true, stroke_width: 0.15, stroke_color: '#000000',
    duration: 6, easing: 'easeInOut', z_index: 2,
    keyframes: [
        { t: 0, x: 0.3, y: 0.3, z: 0, rx: 0, ry: 0, rz: 0, scale: 1, opacity: 1, color: '#ff3366' },
        { t: 3, x: 0.5, y: 0.18, z: 0.35, rx: 30, ry: 20, rz: 45, scale: 1.4, opacity: 0.9, color: '#22cc88' },
        { t: 6, x: 0.8, y: 0.62, z: 0, rx: 0, ry: 0, rz: 360, scale: 1, opacity: 1, color: '#3366ff' }
    ]
});

test('native validate accepts the normalized keyframe model and fills defaults', () => {
    const result = fx.validateAdvanced(nativeEffect());
    assert.equal(result.ok, true);
    assert.deepEqual(result.errors, []);
    assert.equal(result.value.easing, 'easeInOut');
    const defaults = fx.validateAdvanced({ duration: 2, keyframes: [{ t: 0 }, { t: 2 }] });
    assert.equal(defaults.ok, true);
    assert.equal(defaults.value.content, '请输入内容');
    assert.equal(defaults.value.font_family, 'monospace', 'advanced text drawing defaults to fixed-width monospace');
    assert.equal(defaults.value.bold, true);
    assert.equal(defaults.value.text_shadow, true);
    assert.equal(defaults.value.keyframes[0].scale, 1);
    assert.equal(defaults.value.keyframes[0].opacity, 1);
    assert.equal(defaults.value.anchorX, 0, 'native X/Y use the text top-left by default');
    assert.equal(defaults.value.anchorY, 0, 'native X/Y use the text top-left by default');
});

test('native compile evaluates positions, 3D rotation, easing and colors', () => {
    const compiled = fx.compileAdvanced(nativeEffect());
    assert.equal(compiled.duration, 6);
    const a = compiled.evaluate(0);
    assert.equal(a.x, 0.3); assert.equal(a.color, '#ff3366'); assert.equal(a.fontSize, 0.08);
    assert.equal(a.strokeWidth, 0.0015); assert.equal(a.anchorX, 0); assert.equal(a.zIndex, 2);
    const mid = compiled.evaluate(3);
    assert.equal(mid.x, 0.5); assert.equal(mid.y, 0.18); assert.equal(mid.z, 0.35);
    assert.equal(mid.rotateX, 30); assert.equal(mid.rotateY, 20); assert.equal(mid.rotateZ, 45);
    assert.equal(mid.scale, 1.4); assert.equal(mid.opacity, 0.9); assert.equal(mid.color, '#22cc88');
    const between = compiled.evaluate(1.5);
    assert.ok(between.x > 0.3 && between.x < 0.5);
    assert.ok(between.rotateZ > 0 && between.rotateZ < 45);
    assert.ok(between.color.startsWith('#') && between.color.length === 7);
    assert.equal(compiled.evaluate(6).rotateZ, 360);
    assert.equal(compiled.evaluate(-0.01), null);
    assert.equal(compiled.evaluate(6.01), null);
    assert.equal(compiled.evaluate(NaN), null);
    assert.equal(fx.evaluateAdvanced(nativeEffect(), 3).x, 0.5);
});

test('native per-keyframe ease applies to the segment ending at that keyframe', () => {
    const e = {
        content: 'x', duration: 2, easing: 'linear',
        keyframes: [
            { t: 0, x: 0, color: '#000000' },
            { t: 1, x: 0.5, ease: 'easeIn', color: '#ffffff' },
            { t: 2, x: 1, color: '#ffffff' }
        ]
    };
    const c = fx.compileAdvanced(e);
    near(c.evaluate(0.5).x, 0.5 * (0.5 * 0.5 * 0.5)); // target .5 with easeIn cubic at t=.5
    near(c.evaluate(1.5).x, 0.75); // linear second segment from .5 to 1
    near(c.evaluate(0.5).opacity, 1);
});

test('native text-drawing content keeps line breaks, leading spaces and CRLF normalization', () => {
    const drawing = '  /\\\n /  \\\n/    \\\n';
    for (const content of [drawing, '第一行\n  第二行', '  indented\n\n  spaced  ']) {
        const effect = { ...nativeEffect(), content };
        const result = fx.validateAdvanced(effect);
        assert.equal(result.ok, true, JSON.stringify(content));
        assert.equal(result.value.content, content, 'validateAdvanced must not trim or collapse text-drawing content');
        assert.equal(fx.evaluateAdvanced(effect, 0).content, content);
        assert.equal(fx.compileAdvanced(effect).evaluate(3).content, content);
    }
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), content: 'A\r\nB\rC' }).value.content, 'A\nB\nC');
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), content: ' \n\t ' }).ok, false, 'whitespace-only text is still invalid');
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), content: '\n'.repeat(fx.LIMITS.ADV_MAX_CONTENT - 1) + 'x' }).ok, true, 'the full rune cap including line breaks is allowed');
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), content: '\n'.repeat(fx.LIMITS.ADV_MAX_CONTENT) + 'x' }).ok, false, 'one rune over the cap is rejected');
});

test('native validator rejects malformed, unknown or out-of-range effects', () => {
    const bad = [
        null, [], 'x', {},
        { ...nativeEffect(), template: 'html' },
        { ...nativeEffect(), duration: 0.1 },
        { ...nativeEffect(), duration: 61 },
        { ...nativeEffect(), font_size: 0.05 },
        { ...nativeEffect(), font_family: 'url(evil)' },
        { ...nativeEffect(), bold: 'yes' },
        { ...nativeEffect(), easing: 'bounce' },
        { ...nativeEffect(), z_index: 1.5 },
        { ...nativeEffect(), stroke_color: 'red' },
        { ...nativeEffect(), anchorX: 2 },
        { ...nativeEffect(), keyframes: [{ t: 1 }, { t: 6 }] },
        { ...nativeEffect(), keyframes: [{ t: 0 }, { t: 5 }] },
        { ...nativeEffect(), keyframes: [{ t: 0 }, { t: 0 }, { t: 6 }] }
    ];
    bad.forEach((v, i) => assert.equal(fx.validateAdvanced(v).ok, false, 'bad effect ' + i));
    const range = nativeEffect();
    range.keyframes[1].x = 99;
    assert.equal(fx.validateAdvanced(range).ok, false);
    range.keyframes[1].x = 0.5; range.keyframes[1].z = 99;
    assert.equal(fx.validateAdvanced(range).ok, false);
    assert.throws(() => fx.compileAdvanced(range), fx.AdvancedEffectError);
    assert.throws(() => fx.evaluateAdvanced({ template: 'text' }, 0), fx.AdvancedEffectError);
});

test('BAS text objects draw multiple lines with \\n escapes and keep spacing', () => {
    const source = 'def text art { content = "  A A\\n B B\\n    C" x = 10% y = 20% fontSize = 4% }';
    const art = fx.parseBAS(source).objects[0];
    assert.equal(art.evaluate(0).content, '  A A\n B B\n    C');
    assert.equal(art.evaluate(1).content, '  A A\n B B\n    C');
    // BAS string literals still cannot contain a raw newline; use the \n escape.
    assert.throws(() => fx.parseBAS('def text x { content = "A\nB" }'), fx.BASError);
});

test('tiny font sizes accept a 200-character single line and clamp at 0.1%', () => {
    const line = 'A'.repeat(200);
    const result = fx.validateAdvanced({ ...nativeEffect(), content: line, font_size: 0.1 });
    assert.equal(result.ok, true);
    assert.equal(Array.from(result.value.content).length, 200);
    near(result.value.font_size, 0.1);
    near(fx.compileAdvanced({ ...nativeEffect(), content: line, font_size: 0.4 }).evaluate(0).fontSize, 0.004);
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), font_size: 0.05 }).ok, false, 'below 0.1% is rejected');
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), font_size: 0.1 }).ok, true, '0.1% is accepted');
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), font_size: 40 }).ok, true, '40% is still accepted');
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), font_size: 40.1 }).ok, false, 'above 40% is rejected');
});

test('300-character lines and large multi-line text drawings fit the advanced content cap', () => {
    const line300 = '字'.repeat(300);
    const single = fx.validateAdvanced({ ...nativeEffect(), content: line300, font_size: 0.4 });
    assert.equal(single.ok, true, 'a 300-character single line is accepted');
    assert.equal(Array.from(single.value.content).length, 300);
    assert.equal(fx.evaluateAdvanced({ ...nativeEffect(), content: line300, font_size: 0.4 }, 0).content, line300);
    // ~16k characters, like a pasted multi-line character drawing.
    const art = Array.from({ length: 80 }, (_, i) => (' ' + String(i % 10)).repeat(100)).join('\n');
    assert.ok(Array.from(art).length > 16000, 'test drawing is larger than the old 200-char limit by a wide margin');
    const drawing = { ...nativeEffect(), content: art };
    const big = fx.validateAdvanced(drawing);
    assert.equal(big.ok, true, 'a large multi-line text drawing is accepted');
    assert.equal(big.value.content, art, 'large drawing content is preserved exactly');
    assert.equal(fx.evaluateAdvanced(drawing, 0).content, art);
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), content: '\n'.repeat(fx.LIMITS.ADV_MAX_CONTENT - 1) + 'x' }).ok, true, 'the 64000-rune cap is accepted');
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), content: '\n'.repeat(fx.LIMITS.ADV_MAX_CONTENT) + 'x' }).ok, false, '64001 runes are rejected');
});

test('text drawing defaults to fixed-width monospace for visual and BAS', () => {
    const empty = fx.validateAdvanced({ ...nativeEffect(), font_family: '' });
    assert.equal(empty.ok, true);
    assert.equal(empty.value.font_family, 'monospace', 'an empty font falls back to fixed-width monospace');
    const mono = fx.validateAdvanced({ ...nativeEffect(), font_family: 'monospace', content: 'i i\nWWW' });
    assert.equal(mono.ok, true);
    assert.equal(mono.value.font_family, 'monospace');
    assert.equal(fx.evaluateAdvanced({ ...nativeEffect(), font_family: 'monospace' }, 0).fontFamily, 'monospace');
    // Explicitly chosen proportional fonts remain available.
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), font_family: 'Segoe UI' }).value.font_family, 'Segoe UI');
    assert.equal(fx.validateAdvanced({ ...nativeEffect(), font_family: 'sans-serif' }).value.font_family, 'sans-serif');
    const basDefault = fx.parseBAS('def text a { content = "iiiiWWWW" x = 10% y = 20% fontSize = 5% }').objects[0];
    assert.equal(basDefault.evaluate(0).fontFamily, 'monospace', 'BAS text objects default to fixed-width monospace');
    assert.equal(fx.parseBAS('def text empty { content = "x" fontFamily = "" }').objects[0].evaluate(0).fontFamily, 'monospace', 'an explicitly empty BAS fontFamily falls back to monospace');
    assert.equal(fx.parseBAS('def text b { content = "x" fontFamily = "monospace" }').objects[0].evaluate(0).fontFamily, 'monospace');
    assert.equal(fx.parseBAS('def text c { content = "x" fontFamily = "Segoe UI" }').objects[0].evaluate(0).fontFamily, 'Segoe UI');
});

const BASIC = `
def text title {
    content = "BAS 弹幕"
    fontSize = 6%
    x = 10%
    y = 50%
    anchorX = 0.5
    anchorY = 0.5
    color = 0x80D8FF
    bold = 1
}
set title {
    x = 90%
    y = 50%
    rotateZ = 360
    scale = 1.4
    color = 0xFF9100
} 6s
`;

test('BAS parses text objects and interpolates normalized x/y/scale/rotation/color', () => {
    const parsed = fx.parseBAS(BASIC);
    assert.equal(parsed.objects.length, 1);
    const o = parsed.objects[0];
    assert.equal(o.name, 'title');
    assert.equal(o.start, 0);
    assert.equal(o.duration, 6);
    const t0 = o.evaluate(0);
    assert.equal(t0.content, 'BAS 弹幕');
    assert.equal(t0.x, 0.1); assert.equal(t0.y, 0.5);
    assert.equal(t0.fontSize, 0.06); assert.equal(t0.anchorX, 0.5); assert.equal(t0.anchorY, 0.5);
    assert.equal(t0.color, '#80d8ff'); assert.equal(t0.bold, true);
    const t3 = o.evaluate(3);
    near(t3.x, 0.5); near(t3.y, 0.5); near(t3.rotateZ, 180); near(t3.scale, 1.2);
    assert.equal(t3.color, '#c0b580');
    const t6 = o.evaluate(6);
    near(t6.x, 0.9); near(t6.rotateZ, 360); near(t6.scale, 1.4); assert.equal(t6.color, '#ff9100');
    assert.equal(o.evaluate(-0.1), null); assert.equal(o.evaluate(6.01), null);
});

test('BAS positioning: percent and reference-coordinate values, offsets and defaults', () => {
    const p = fx.parseBAS(`
      def text a { content = "a" x = 50% y = 25% fontSize = 10% }
      def text b { content = "b" x = 640 y = 360 fontSize = 25 anchorX = 0.5 anchorY = 0.5 }
    `);
    const a = p.objects.find(o => o.name === 'a').evaluate(0);
    const b = p.objects.find(o => o.name === 'b').evaluate(0);
    assert.equal(a.x, 0.5); assert.equal(a.y, 0.25); assert.equal(a.fontSize, 0.10);
    assert.equal(a.anchorX, 0); assert.equal(a.anchorY, 0);
    assert.equal(b.x, 0.5); assert.equal(b.y, 0.5); assert.equal(b.fontSize, 25 / 1280);
    assert.equal(b.anchorX, 0.5);
    assert.equal(p.objects[0].duration, 4, 'no-animation text defaults to 4 seconds');
});

test('BAS then-chain is sequential across objects and parallel sets run together', () => {
    const seq = fx.parseBAS(`
      def text a { content = "a" x = 0 y = 10% }
      def text b { content = "b" x = 0 y = 80% }
      set a { x = 40% } 1s
      then set b { y = 20% } 1s
      then set a { x = 0 } 1s
      then set b { y = 80% } 1s
    `);
    const a = seq.objects.find(o => o.name === 'a');
    const b = seq.objects.find(o => o.name === 'b');
    near(a.evaluate(0.5).x, 0.2);
    near(a.evaluate(1.5).x, 0.4); // b is animating now; a holds
    near(b.evaluate(1.5).y, 0.5);
    near(a.evaluate(2.5).x, 0.2);
    near(b.evaluate(3.5).y, 0.5);
    near(a.duration, 3); near(b.duration, 4);

    const par = fx.parseBAS(`
      def text a { x = 0 y = 0 alpha = 0 }
      set a { x = 100% } 2s
      set a { alpha = 1 } 4s
    `);
    const pa = par.objects[0];
    near(pa.evaluate(1).x, 0.5); near(pa.evaluate(1).opacity, 0.25);
    near(pa.evaluate(2).x, 1); near(pa.duration, 4);
});

test('BAS supports parallel groups, timing units, easing aliases and warnings', () => {
    const p = fx.parseBAS(`
      def text a { x = 0 y = 0 }
      def text b { x = 10% y = 10% }
      { set a { x = 100% } 2s set b { x = 50% } 3s } 4s
      set a { y = 50% } 500ms, "ease-in"
    `);
    const a = p.objects.find(o => o.name === 'a');
    const b = p.objects.find(o => o.name === 'b');
    near(a.evaluate(2).x, 1); near(a.evaluate(0.25).y, 0.0625); // ease-in cubic at 50%
    near(a.evaluate(2).y, 0.5);
    near(b.evaluate(3).x, 0.5);

    const units = fx.parseBAS(`
      def text t { x = 0 }
      set t { x = 100% } 20.5s500ms
      def text u { x = 0 }
      set u { x = 100% } 1m30s
    `);
    assert.equal(units.objects.find(o => o.name === 't').duration, 21);
    assert.equal(units.objects.find(o => o.name === 'u').duration, 90);

    const warnings = fx.parseBAS(`
      def text c { content = "x" unknownProp = 2 }
      set c { x = 50%; bold = 0; zIndex = 4 } 1s, "made-up-ease"
    `);
    assert.ok(warnings.warnings.some(w => w.code === 'UNKNOWN_ATTRIBUTE'));
    assert.ok(warnings.warnings.some(w => w.code === 'UNKNOWN_EASING'));
    assert.ok(warnings.warnings.some(w => w.code === 'UNSUPPORTED_ANIMATION_PROPERTY'));
    near(warnings.objects[0].evaluate(.5).x, .25); // unknown easing falls back to linear
});

test('BAS non-animatable content/fontSize switch at block end; declared duration is honored', () => {
    const p = fx.parseBAS(`
      def text c { content = "before" fontSize = 5% }
      set c { content = "after"; fontSize = 10% } 2s
    `);
    const c = p.objects[0];
    assert.equal(c.duration, 2);
    assert.equal(c.evaluate(0).content, 'before');
    assert.equal(c.evaluate(1.9).content, 'before');
    assert.equal(c.evaluate(2).content, 'after');
    near(c.evaluate(2).fontSize, .10);
    const short = fx.parseBAS(`def text s { content = "x" } set s { alpha = 0 } 5s`).objects[0];
    // Explicit duration truncates the object (official lifecycle rule).
    const truncated = fx.parseBAS(`def text s { content = "x" duration = 2s } set s { alpha = 0 } 5s`).objects[0];
    assert.equal(truncated.duration, 2);
    assert.equal(truncated.evaluate(2.1), null);
    assert.equal(short.duration, 5);
});

test('BAS parser is non-executing: markup stays literal text and CSS injection is rejected', () => {
    const xss = `<img src=x onerror=alert(1)>"'"` + `'`;
    const p = fx.parseBAS(`def text safe { content = ${JSON.stringify(xss)} }`);
    assert.equal(p.objects[0].evaluate(0).content, xss);
    for (const bad of [
        `def text x { fontFamily = "foo\\";background:url(evil);x:\\"" }`,
        `def path p { d = "M0 0" }`,
        `def button b { text = "x" }`,
        `def text x { parent = "stage" }`,
        `def text hasOwnProperty { content = "x" }`,
        `def text __proto__ { content = "x" }`,
        `def text x { content = "x" } set missing { x = 1% } 1s`,
        `def text x { content = "x" } set x { x = 1% } 1s then`,
        `def text x { content = "x"`,
        `def text x { content = "x\\`,
        `/* never ends`
    ]) {
        assert.throws(() => fx.parseBAS(bad), fx.BASError, bad);
    }
    const injection = fx.parseBAS(`def text x { content = "x" } set x { x = 1% } 1s, "linear;background:url(evil)"`);
    assert.ok(injection.warnings.some(w => w.code === 'UNKNOWN_EASING'));
    assert.equal(injection.objects[0].evaluate(0.5).x, 0.005);
});

test('BAS limits reject oversized scripts and excessive definitions', () => {
    assert.throws(() => fx.parseBAS('x'.repeat(fx.LIMITS.BAS_MAX_LENGTH + 1)), fx.BASError);
    assert.throws(() => fx.parseBAS(''), fx.BASError);
    let many = '';
    for (let i = 0; i < 25; i++) many += 'def text t' + i + ' { content = "x" }\n';
    assert.throws(() => fx.parseBAS(many), fx.BASError);
});
