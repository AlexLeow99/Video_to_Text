/* Account favorites: server-persisted, login-gated star toggles shared by the
   home cards, the player action bar and the favorites page. The initial state
   is server-rendered; this script keeps every matching button in sync and
   resynchronizes from /api/favorites after an in-place login or bfcache
   restore. */
(function () {
    'use strict';

    var favoriteSet = new Set();
    var busy = new Set();
    var refreshInFlight = null;

    function txt(key, fallback) {
        return window.T ? window.T(key, fallback) : (fallback || key);
    }
    function fmt(key, params, fallback) {
        return window.TF ? window.TF(key, params, fallback) : txt(key, fallback);
    }
    function toast(message) {
        if (window.showAppToast) window.showAppToast(message);
    }
    function isLoggedIn() {
        return !!(window.CURRENT_USER && String(window.CURRENT_USER).trim());
    }
    function buttons() {
        return Array.prototype.slice.call(document.querySelectorAll('[data-favorite-filename]'));
    }

    function paintButton(btn) {
        var filename = btn.getAttribute('data-favorite-filename');
        if (!filename) return;
        var active = favoriteSet.has(filename);
        var pending = busy.has(filename);
        var label = btn.querySelector('[data-favorite-label]');
        var action;

        btn.classList.toggle('is-favorited', active);
        btn.classList.toggle('is-busy', pending);
        if (pending) btn.setAttribute('aria-busy', 'true');
        else btn.removeAttribute('aria-busy');
        btn.setAttribute('aria-pressed', active ? 'true' : 'false');

        if (label) {
            var onKey = btn.getAttribute('data-label-on') || 'library.favorited';
            var offKey = btn.getAttribute('data-label-off') || 'library.favorite';
            action = active ? txt(onKey) : txt(offKey);
            label.textContent = action;
        } else {
            action = active ? txt('library.remove_favorite') : txt('library.favorite');
        }
        var title = btn.getAttribute('data-favorite-title') || '';
        var aria = title ? fmt('library.toggle_aria', { action: action, title: title }, action) : action;
        btn.setAttribute('aria-label', aria);
        if (!label) btn.setAttribute('title', aria);
    }

    function paintAll() {
        buttons().forEach(paintButton);
    }

    function seedFromDom() {
        favoriteSet = new Set();
        buttons().forEach(function (btn) {
            if (btn.getAttribute('aria-pressed') === 'true') {
                favoriteSet.add(btn.getAttribute('data-favorite-filename'));
            }
        });
        paintAll();
    }

    function updateFavoritesPage() {
        var page = document.getElementById('favoritesPage');
        if (!page) return;
        var cards = Array.prototype.slice.call(page.querySelectorAll('[data-favorite-card]'));
        var grid = document.getElementById('favoritesGrid');
        var empty = document.getElementById('favoriteEmptyState');
        var count = document.getElementById('favoritesCount');
        if (grid) grid.hidden = cards.length === 0;
        if (empty) empty.hidden = cards.length > 0;
        if (count) count.textContent = fmt('library.favorites_count', { count: cards.length });
    }

    function removeFavoriteCard(filename) {
        var page = document.getElementById('favoritesPage');
        if (!page) return;
        var cards = Array.prototype.slice.call(page.querySelectorAll('[data-favorite-card]'));
        var index = cards.findIndex(function (card) {
            return card.getAttribute('data-favorite-card') === filename;
        });
        if (index < 0) return;
        var next = cards[index + 1] || cards[index - 1] || null;
        cards[index].remove();
        updateFavoritesPage();
        var target = next && document.contains(next)
            ? (next.querySelector('.favorite-title') || next.querySelector('a, button'))
            : document.getElementById('favoritesHeading');
        if (target) target.focus();
    }

    function refreshFromServer() {
        if (!isLoggedIn()) {
            favoriteSet = new Set();
            paintAll();
            return Promise.resolve(null);
        }
        if (refreshInFlight) return refreshInFlight;
        var request = fetch('/api/favorites', {
            headers: { 'Accept': 'application/json' },
            credentials: 'same-origin'
        }).then(function (res) {
            if (res.status === 401) {
                // The session expired since the page was rendered.
                favoriteSet = new Set();
                paintAll();
                return null;
            }
            if (!res.ok) throw new Error('favorites ' + res.status);
            return res.json();
        }).then(function (data) {
            if (!data || !Array.isArray(data.favorites)) return null;
            favoriteSet = new Set(data.favorites.map(String));
            paintAll();
            return favoriteSet;
        }).catch(function (err) {
            if (window.console && console.warn) console.warn('favorites sync failed', err);
            return null;
        });
        var wrapped = request.finally(function () {
            if (refreshInFlight === wrapped) refreshInFlight = null;
        });
        refreshInFlight = wrapped;
        return wrapped;
    }

    function openFavoriteLogin(filename, trigger) {
        var message = txt('library.favorite_login');
        if (typeof window.openLoginModal !== 'function') {
            window.alert(message);
            return;
        }
        window.openLoginModal({
            message: message,
            trigger: trigger || document.activeElement || null,
            onSuccess: function () {
                setFavorite(filename, true, { quiet: true, fromLogin: true });
            }
        });
    }

    function setFavorite(filename, desired, options) {
        options = options || {};
        if (!filename) return Promise.resolve(false);
        if (!isLoggedIn()) {
            if (!options.fromLogin) openFavoriteLogin(filename, options.trigger);
            return Promise.resolve(false);
        }
        var pendingRefresh = refreshInFlight || Promise.resolve();
        return pendingRefresh.then(function () {
            if (!isLoggedIn() || busy.has(filename)) return false;
            var currently = favoriteSet.has(filename);
            if (currently === desired) {
                paintAll();
                return true;
            }
            busy.add(filename);
            paintAll();
            return fetch('/api/videos/' + encodeURIComponent(filename) + '/favorite', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'Accept': 'application/json' },
                credentials: 'same-origin',
                body: JSON.stringify({ favorited: desired })
            }).then(function (res) {
                return res.json().catch(function () { return {}; }).then(function (data) {
                    if (res.status === 401) {
                        busy.delete(filename);
                        paintAll();
                        openFavoriteLogin(filename, options.trigger);
                        return false;
                    }
                    if (!res.ok) {
                        var failure = new Error((data && data.error) || txt('library.favorite_failed'));
                        failure.userMessage = true;
                        throw failure;
                    }
                    busy.delete(filename);
                    if (desired) favoriteSet.add(filename);
                    else favoriteSet.delete(filename);
                    paintAll();
                    document.dispatchEvent(new CustomEvent('favorites:change', {
                        detail: { filename: filename, favorited: desired }
                    }));
                    if (!options.quiet) {
                        toast(desired ? txt('library.favorite_added') : txt('library.favorite_removed'));
                    }
                    return true;
                });
            }).catch(function (err) {
                busy.delete(filename);
                paintAll();
                toast(err && err.userMessage ? err.message : txt('library.favorite_failed'));
                return false;
            });
        });
    }

    document.addEventListener('click', function (event) {
        var btn = event.target && event.target.closest
            ? event.target.closest('[data-favorite-filename]')
            : null;
        if (!btn) return;
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        var filename = btn.getAttribute('data-favorite-filename');
        if (!isLoggedIn()) {
            openFavoriteLogin(filename, btn);
            return;
        }
        if (busy.has(filename)) return;
        setFavorite(filename, !favoriteSet.has(filename), { trigger: btn });
    });

    document.addEventListener('favorites:change', function (event) {
        var detail = event && event.detail;
        if (detail && !detail.favorited) removeFavoriteCard(detail.filename);
    });

    document.addEventListener('auth:login', function () {
        refreshFromServer();
    });

    window.addEventListener('pageshow', function (event) {
        if (event.persisted && isLoggedIn()) refreshFromServer();
    });

    function init() {
        if (!document.querySelector('[data-favorite-filename]') && !document.getElementById('favoritesPage')) return;
        seedFromDom();
        updateFavoritesPage();
    }

    // The script is loaded at the end of the body; this also works if it is
    // ever moved into the head.
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
    else init();
})();
