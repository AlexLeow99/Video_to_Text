/* Shared helpers: i18n access, toast auto-dismiss, lightbox, theme + accent. */

window.T = function (key, fallback) {
    var dict = window.I18N || {};
    return dict[key] || fallback || key;
};

window.TF = function (key, params, fallback) {
    var text = window.T(key, fallback);
    if (params) {
        Object.keys(params).forEach(function (name) {
            text = text.split('{' + name + '}').join(params[name]);
        });
    }
    return text;
};

document.addEventListener('DOMContentLoaded', function () {
    /* toasts */
    document.querySelectorAll('.toast').forEach(function (toast) {
        setTimeout(function () { toast.classList.add('hide'); }, 4500);
    });

    /* lightbox */
    var lightbox = document.getElementById('lightbox');
    if (lightbox) {
        var lightboxImg = lightbox.querySelector('img');
        window.openLightbox = function (src) {
            lightboxImg.src = src;
            lightbox.hidden = false;
        };
        lightbox.addEventListener('click', function () {
            lightbox.hidden = true;
            lightboxImg.src = '';
        });
        document.addEventListener('keydown', function (event) {
            if (event.key === 'Escape') lightbox.hidden = true;
        });
    }

    /* account dropdown: hover opens it; a click pins it until dismissed */
    document.querySelectorAll('.account-menu').forEach(function (menu) {
        var trigger = menu.querySelector('.avatar-trigger');
        if (!trigger) return;
        var pinned = false;
        var hovered = false;
        var dismissed = false;

        function sync() {
            var open = pinned || (hovered && !dismissed);
            menu.classList.toggle('open', open);
            trigger.setAttribute('aria-expanded', open ? 'true' : 'false');
        }
        menu.addEventListener('pointerenter', function (event) {
            if (event.pointerType === 'touch') return;
            hovered = true;
            sync();
        });
        menu.addEventListener('pointerleave', function () {
            hovered = false;
            dismissed = false;
            sync();
        });
        trigger.addEventListener('click', function () {
            if (pinned) {
                pinned = false;
                dismissed = hovered;
            } else {
                pinned = true;
                dismissed = false;
            }
            sync();
        });
        menu.addEventListener('focusout', function (event) {
            if (!menu.contains(event.relatedTarget)) {
                pinned = false;
                dismissed = hovered;
                sync();
            }
        });
        document.addEventListener('pointerdown', function (event) {
            if (!menu.contains(event.target)) {
                pinned = false;
                hovered = false;
                dismissed = false;
                sync();
            }
        });
        document.addEventListener('keydown', function (event) {
            if (event.key === 'Escape' && (pinned || (hovered && !dismissed))) {
                pinned = false;
                dismissed = hovered;
                sync();
                trigger.focus();
            }
        });
    });

    /* theme toggle (dark <-> light) */
    var themeBtn = document.getElementById('themeToggle');
    function isLight() { return document.documentElement.dataset.theme === 'light'; }
    function syncThemeIcon() {
        if (themeBtn) themeBtn.textContent = isLight() ? '\uD83C\uDF19' : '\u2600\uFE0F';
    }
    syncThemeIcon();
    if (themeBtn) {
        themeBtn.addEventListener('click', function () {
            document.documentElement.dataset.theme = isLight() ? 'dark' : 'light';
            try { localStorage.setItem('theme', document.documentElement.dataset.theme); } catch (e) {}
            syncThemeIcon();
        });
    }

    /* accent color picker */
    var colorInput = document.getElementById('accentPicker');
    function applyAccent(color) {
        if (!/^#[0-9a-fA-F]{6}$/.test(color)) return;
        document.documentElement.style.setProperty('--accent', color);
        try { localStorage.setItem('accent', color); } catch (e) {}
        if (colorInput) colorInput.value = color;
    }
    try {
        var savedAccent = localStorage.getItem('accent');
        if (savedAccent && colorInput) colorInput.value = savedAccent;
    } catch (e) {}
    document.querySelectorAll('.accent-dot').forEach(function (dot) {
        dot.addEventListener('click', function () { applyAccent(dot.dataset.color); });
    });
    if (colorInput) {
        colorInput.addEventListener('input', function () { applyAccent(colorInput.value); });
    }
});
