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

    /* public profile preview: avatars/names open a small card first */
    var userPreview = document.getElementById('userPreview');
    if (userPreview) {
        var previewCard = userPreview.querySelector('.user-preview-card');
        var previewLoading = document.getElementById('userPreviewLoading');
        var previewError = document.getElementById('userPreviewError');
        var previewBody = document.getElementById('userPreviewBody');
        var previewAvatar = document.getElementById('userPreviewAvatar');
        var previewName = document.getElementById('userPreviewName');
        var previewHandle = document.getElementById('userPreviewHandle');
        var previewBio = document.getElementById('userPreviewBio');
        var previewJoined = document.getElementById('userPreviewJoined');
        var previewVideos = document.getElementById('userPreviewVideos');
        var previewWatch = document.getElementById('userPreviewWatch');
        var previewComments = document.getElementById('userPreviewComments');
        var previewDanmaku = document.getElementById('userPreviewDanmaku');
        var previewLink = document.getElementById('userPreviewLink');
        var previewSeq = 0;
        var previewRequest = null;
        var previewReturnFocus = null;

        function closeUserPreview() {
            if (userPreview.hidden) return;
            previewSeq += 1;
            if (previewRequest && previewRequest.abort) previewRequest.abort();
            previewRequest = null;
            userPreview.hidden = true;
            document.body.classList.remove('user-preview-open');
            previewLoading.hidden = true;
            previewBody.hidden = true;
            previewError.hidden = true;
            var target = previewReturnFocus;
            previewReturnFocus = null;
            if (target && document.contains(target) && target.focus) target.focus({ preventScroll: true });
        }

        function renderUserPreview(data) {
            var name = data.display_name || data.username || '';
            var bio = data.bio || '';
            var stats = data.stats || {};
            previewAvatar.src = data.avatar_url || ('/avatar/' + encodeURIComponent(data.username || ''));
            previewAvatar.alt = name;
            previewName.textContent = name;
            previewHandle.textContent = '@' + (data.username || '');
            previewBio.textContent = bio || T('user_preview.no_bio');
            previewBio.classList.toggle('is-empty', !bio);
            previewJoined.textContent = data.joined ? TF('profile.joined', { date: data.joined }) : '';
            previewVideos.textContent = stats.videos || 0;
            previewWatch.textContent = stats.watch_time || '0 min';
            previewComments.textContent = stats.comments || 0;
            previewDanmaku.textContent = stats.danmaku || 0;
            previewLink.href = data.profile_url || ('/u/' + encodeURIComponent(data.username || ''));
            previewCard.setAttribute('aria-label', name || T('user_preview.dialog_label'));
        }

        function openUserPreview(username, trigger) {
            if (!username) return;
            previewSeq += 1;
            var seq = previewSeq;
            if (previewRequest && previewRequest.abort) previewRequest.abort();
            previewRequest = typeof AbortController !== 'undefined' ? new AbortController() : null;
            previewReturnFocus = trigger || document.activeElement;
            userPreview.hidden = false;
            document.body.classList.add('user-preview-open');
            previewCard.setAttribute('aria-busy', 'true');
            previewCard.setAttribute('aria-label', T('user_preview.dialog_label'));
            previewLoading.hidden = false;
            previewBody.hidden = true;
            previewError.hidden = true;
            previewError.textContent = '';
            var closeButton = userPreview.querySelector('.user-preview-close');
            if (closeButton) closeButton.focus({ preventScroll: true });

            var options = { headers: { 'Accept': 'application/json' } };
            if (previewRequest) options.signal = previewRequest.signal;
            fetch('/api/users/' + encodeURIComponent(username) + '/preview', options)
                .then(function (response) {
                    return response.json().catch(function () { return {}; }).then(function (data) {
                        return { ok: response.ok, data: data };
                    });
                })
                .then(function (result) {
                    if (seq !== previewSeq) return;
                    if (!result.ok) throw new Error((result.data && result.data.error) || T('user_preview.load_failed'));
                    renderUserPreview(result.data);
                    previewCard.setAttribute('aria-busy', 'false');
                    previewLoading.hidden = true;
                    previewBody.hidden = false;
                })
                .catch(function (err) {
                    if (seq !== previewSeq || (err && err.name === 'AbortError')) return;
                    previewCard.setAttribute('aria-busy', 'false');
                    previewLoading.hidden = true;
                    previewBody.hidden = true;
                    previewError.textContent = (err && err.name !== 'TypeError' && err.message)
                        ? err.message : T('user_preview.load_failed');
                    previewError.hidden = false;
                });
        }

        document.addEventListener('click', function (event) {
            var trigger = event.target && event.target.closest ? event.target.closest('[data-user-preview]') : null;
            if (!trigger || !trigger.getAttribute('data-user-preview')) return;
            event.preventDefault();
            openUserPreview(trigger.getAttribute('data-user-preview'), trigger);
        });
        userPreview.querySelectorAll('[data-user-preview-close]').forEach(function (el) {
            el.addEventListener('click', closeUserPreview);
        });
        previewLink.addEventListener('click', closeUserPreview);
        document.addEventListener('keydown', function (event) {
            if (userPreview.hidden) return;
            if (event.key === 'Escape') {
                event.preventDefault();
                closeUserPreview();
                return;
            }
            if (event.key !== 'Tab') return;
            var focusable = Array.prototype.slice.call(
                userPreview.querySelectorAll('button:not([disabled]), a[href]')
            ).filter(function (el) { return el.getClientRects().length > 0; });
            if (!focusable.length) return;
            var first = focusable[0];
            var last = focusable[focusable.length - 1];
            if (event.shiftKey && (document.activeElement === first || !previewCard.contains(document.activeElement))) {
                event.preventDefault();
                last.focus();
            } else if (!event.shiftKey && (document.activeElement === last || !previewCard.contains(document.activeElement))) {
                event.preventDefault();
                first.focus();
            }
        });
    }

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
