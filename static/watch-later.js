/* Account "Watch later": server-persisted, login-gated clock toggles shared by
   the home cards and the watch-later page. The initial state is server-rendered;
   this script keeps every matching button in sync, removes a card once it is
   removed from the watch-later page, and resynchronizes from /api/watch-later
   after an in-place login or bfcache restore. */
(function () {
    'use strict';

    var watchLaterSet = new Set();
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
        return Array.prototype.slice.call(document.querySelectorAll('[data-watch-later-filename]'));
    }
    function watchLaterPage() {
        return document.getElementById('watchLaterPage');
    }
    function pageCards(page) {
        return Array.prototype.slice.call(page.querySelectorAll('[data-watch-later-card]'));
    }

    function paintButton(btn) {
        var filename = btn.getAttribute('data-watch-later-filename');
        if (!filename) return;
        var active = watchLaterSet.has(filename);
        var pending = busy.has(filename);
        var label = btn.querySelector('[data-watch-later-label]');
        var action = active ? txt('library.watch_later_remove') : txt('library.watch_later_add');
        var title = btn.getAttribute('data-watch-later-title') || '';

        btn.classList.toggle('is-active', active);
        btn.classList.toggle('is-busy', pending);
        if (pending) btn.setAttribute('aria-busy', 'true');
        else btn.removeAttribute('aria-busy');
        btn.setAttribute('aria-pressed', active ? 'true' : 'false');
        if (label) label.textContent = action;

        var ariaKey = active ? 'library.watch_later_remove_aria' : 'library.watch_later_add_aria';
        var aria = title ? fmt(ariaKey, { title: title }, action) : action;
        btn.setAttribute('aria-label', aria);
        btn.setAttribute('title', aria);
    }

    function paintAll() {
        buttons().forEach(paintButton);
    }

    function seedFromDom() {
        watchLaterSet = new Set();
        buttons().forEach(function (btn) {
            if (btn.getAttribute('aria-pressed') === 'true') {
                watchLaterSet.add(btn.getAttribute('data-watch-later-filename'));
            }
        });
        paintAll();
    }

    // Recompute the page count and grid/empty-state visibility from the cards
    // that are actually in the DOM.
    function updateWatchLaterPage() {
        var page = watchLaterPage();
        if (!page) return;
        var cards = pageCards(page);
        var grid = document.getElementById('watchLaterGrid');
        var empty = document.getElementById('watchLaterEmptyState');
        var count = document.getElementById('watchLaterCount');
        if (grid) grid.hidden = cards.length === 0;
        if (empty) empty.hidden = cards.length > 0;
        if (count) count.textContent = fmt('library.watch_later_count', { count: cards.length });
    }

    // After a successful toggle-off, drop the card for that video and move
    // keyboard focus to the next card's title (or the section heading).
    function removeWatchLaterCard(filename) {
        var page = watchLaterPage();
        if (!page) return;
        var cards = pageCards(page);
        var index = cards.findIndex(function (card) {
            return card.getAttribute('data-watch-later-card') === filename;
        });
        if (index < 0) return;
        var next = cards[index + 1] || cards[index - 1] || null;
        cards[index].remove();
        updateWatchLaterPage();
        var target = next && document.contains(next)
            ? (next.querySelector('.favorite-title') || next.querySelector('a, button'))
            : document.getElementById('watchLaterHeading');
        if (target) target.focus();
    }

    // Resynchronization may learn that a card is no longer saved (for example
    // after removing it on another page and restoring this page from bfcache).
    function pruneWatchLaterPage() {
        var page = watchLaterPage();
        if (!page) return;
        var cards = pageCards(page);
        var changed = false;
        cards.forEach(function (card) {
            var filename = card.getAttribute('data-watch-later-card');
            if (!watchLaterSet.has(filename)) {
                card.remove();
                changed = true;
            }
        });
        if (changed) updateWatchLaterPage();
    }

    function refreshFromServer() {
        if (!isLoggedIn()) {
            watchLaterSet = new Set();
            paintAll();
            return Promise.resolve(null);
        }
        if (refreshInFlight) return refreshInFlight;
        var request = fetch('/api/watch-later', {
            headers: { 'Accept': 'application/json' },
            credentials: 'same-origin'
        }).then(function (res) {
            if (res.status === 401) {
                // The session expired since the page was rendered.
                watchLaterSet = new Set();
                paintAll();
                return null;
            }
            if (!res.ok) throw new Error('watch later ' + res.status);
            return res.json();
        }).then(function (data) {
            if (!data || !Array.isArray(data.watchLater)) return null;
            watchLaterSet = new Set(data.watchLater.map(String));
            paintAll();
            pruneWatchLaterPage();
            return watchLaterSet;
        }).catch(function (err) {
            if (window.console && console.warn) console.warn('watch later sync failed', err);
            return null;
        });
        var wrapped = request.finally(function () {
            if (refreshInFlight === wrapped) refreshInFlight = null;
        });
        refreshInFlight = wrapped;
        return wrapped;
    }

    function openWatchLaterLogin(filename, trigger) {
        var message = txt('library.watch_later_login');
        if (typeof window.openLoginModal !== 'function') {
            if (typeof window.alert === 'function') window.alert(message);
            else toast(message);
            return;
        }
        window.openLoginModal({
            message: message,
            trigger: trigger || document.activeElement || null,
            onSuccess: function () {
                // fromLogin keeps setWatchLater from opening the login dialog
                // again if the session is still settling; the new user may
                // still need the state refreshed first.
                setWatchLater(filename, true, { quiet: true, fromLogin: true });
            }
        });
    }

    // Restore the pre-request state for one filename after a failed request.
    function settleFailure(filename, previous) {
        busy.delete(filename);
        if (previous) watchLaterSet.add(filename);
        else watchLaterSet.delete(filename);
        paintAll();
    }

    function setWatchLater(filename, desired, options) {
        options = options || {};
        if (!filename) return Promise.resolve(false);
        if (!isLoggedIn()) {
            if (!options.fromLogin) openWatchLaterLogin(filename, options.trigger);
            return Promise.resolve(false);
        }
        var pendingRefresh = refreshInFlight || Promise.resolve();
        return pendingRefresh.then(function () {
            if (!isLoggedIn() || busy.has(filename)) return false;
            var previous = watchLaterSet.has(filename);
            if (previous === desired) {
                paintAll();
                return true;
            }
            // Optimistically flip every matching button; roll back on failure.
            busy.add(filename);
            if (desired) watchLaterSet.add(filename);
            else watchLaterSet.delete(filename);
            paintAll();
            return fetch('/api/videos/' + encodeURIComponent(filename) + '/watch-later', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'Accept': 'application/json' },
                credentials: 'same-origin',
                body: JSON.stringify({ watchLater: desired })
            }).then(function (res) {
                return res.json().catch(function () { return {}; }).then(function (data) {
                    if (res.status === 401) {
                        settleFailure(filename, previous);
                        if (!options.fromLogin) openWatchLaterLogin(filename, options.trigger);
                        else toast(txt('library.watch_later_login'));
                        return false;
                    }
                    if (!res.ok) {
                        var failure = new Error((data && data.error) || txt('library.watch_later_failed'));
                        failure.userMessage = true;
                        throw failure;
                    }
                    busy.delete(filename);
                    if (data && typeof data.watchLater === 'boolean') {
                        if (data.watchLater) watchLaterSet.add(filename);
                        else watchLaterSet.delete(filename);
                    } else if (desired) {
                        watchLaterSet.add(filename);
                    } else {
                        watchLaterSet.delete(filename);
                    }
                    paintAll();
                    document.dispatchEvent(new CustomEvent('watchlater:change', {
                        detail: { filename: filename, watchLater: desired }
                    }));
                    if (!options.quiet) {
                        toast(desired ? txt('library.watch_later_added') : txt('library.watch_later_removed'));
                    }
                    return true;
                });
            }).catch(function (err) {
                settleFailure(filename, previous);
                toast(err && err.userMessage ? err.message : txt('library.watch_later_failed'));
                return false;
            });
        });
    }

    document.addEventListener('click', function (event) {
        var btn = event.target && event.target.closest
            ? event.target.closest('[data-watch-later-filename]')
            : null;
        if (!btn) return;
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        var filename = btn.getAttribute('data-watch-later-filename');
        if (!filename) return;
        if (!isLoggedIn()) {
            openWatchLaterLogin(filename, btn);
            return;
        }
        if (busy.has(filename)) return;
        setWatchLater(filename, !watchLaterSet.has(filename), { trigger: btn });
    });

    document.addEventListener('watchlater:change', function (event) {
        var detail = event && event.detail;
        if (detail && detail.watchLater === false) removeWatchLaterCard(detail.filename);
    });

    document.addEventListener('auth:login', function () {
        refreshFromServer();
    });

    window.addEventListener('pageshow', function (event) {
        if (event.persisted && isLoggedIn()) refreshFromServer();
    });

    function init() {
        if (!document.querySelector('[data-watch-later-filename]') && !watchLaterPage()) return;
        seedFromDom();
        updateWatchLaterPage();
    }

    // The script is loaded at the end of the body; this also works if it is
    // ever moved into the head.
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
    else init();
})();