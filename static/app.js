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

/* One shared SSE link per player page. Danmaku updates and "new comment"
   hints subscribe through DOM events (realtime:*), so a page has only one
   stream for both. Hidden tabs close it and catch up on return; EventSource
   handles transient drops. Idle connections receive heartbeats only. */
(function initVideoRealtime() {
    var source = null;
    var everConnected = false;
    var reconnectTimer = 0;
    var reconnectDelay = 5000;

    function pageFilename() {
        return typeof FILENAME !== 'undefined' ? String(FILENAME || '') : '';
    }
    function supported() {
        return typeof window.EventSource === 'function' && !!pageFilename()
            && !!document.getElementById('video') && !!document.getElementById('commentsSection');
    }
    function emit(name, detail) {
        document.dispatchEvent(new CustomEvent('realtime:' + name, { detail: detail || {} }));
    }
    function sync(reason) {
        emit('sync', { reason: reason || '' });
    }
    function clearReconnect() {
        if (!reconnectTimer) return;
        window.clearTimeout(reconnectTimer);
        reconnectTimer = 0;
    }
    function queueReconnect() {
        if (reconnectTimer || document.hidden || !supported()) return;
        reconnectTimer = window.setTimeout(function () {
            reconnectTimer = 0;
            connect();
        }, reconnectDelay);
    }
    function connect() {
        if (!supported() || document.hidden || source) return;
        var current;
        try {
            current = new EventSource('/api/events/' + encodeURIComponent(pageFilename()));
        } catch (err) {
            queueReconnect();
            return;
        }
        source = current;
        current.onopen = function () {
            if (source !== current) return;
            clearReconnect();
            if (everConnected) sync('reconnect');
            everConnected = true;
        };
        current.onmessage = function (event) {
            if (source !== current) return;
            var message = null;
            try { message = JSON.parse(event.data); } catch (err) { return; }
            if (!message || typeof message.type !== 'string') return;
            emit(message.type, message);
        };
        current.onerror = function () {
            if (source !== current) return;
            // CONNECTING means the browser is retrying automatically. CLOSED
            // means it gave up (e.g. a temporary server error); retry gently.
            if (current.readyState === 2) {
                try { current.close(); } catch (err) {}
                source = null;
                queueReconnect();
            }
        };
    }
    function disconnect() {
        clearReconnect();
        if (!source) return;
        var old = source;
        source = null;
        try { old.close(); } catch (err) {}
        old.onopen = null;
        old.onmessage = null;
        old.onerror = null;
    }
    window.VideoRealtime = {
        connect: connect,
        disconnect: disconnect,
        sync: function () { sync('manual'); },
        isSupported: supported,
        isConnected: function () { return !!source && source.readyState === 1; }
    };
    document.addEventListener('visibilitychange', function () {
        if (document.hidden) {
            disconnect();
            return;
        }
        var hadOpenSource = !!source && source.readyState === 1;
        connect();
        if (hadOpenSource || !supported()) sync('visible');
    });
    window.addEventListener('pagehide', disconnect);
    window.addEventListener('pageshow', function (event) {
        if (!event.persisted) return;
        var hadOpenSource = !!source && source.readyState === 1;
        connect();
        if (hadOpenSource || !supported()) sync('restore');
    });
    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', connect);
    } else {
        connect();
    }
})();

document.addEventListener('DOMContentLoaded', function () {
    /* toasts */
    document.querySelectorAll('.toast').forEach(function (toast) {
        setTimeout(function () { toast.classList.add('hide'); }, 4500);
    });

    /* Image viewer: show the compressed preview first. The original is fetched
       only after an explicit "View original" click and is released on close. */
    var lightbox = document.getElementById('lightbox');
    if (lightbox) {
        var lbImg = document.getElementById('lightboxImg');
        var lbLoading = document.getElementById('lightboxLoading');
        var lbClose = document.getElementById('lightboxClose');
        var lbPrev = document.getElementById('lightboxPrev');
        var lbNext = document.getElementById('lightboxNext');
        var lbCounter = document.getElementById('lightboxCounter');
        var lbMode = document.getElementById('lightboxMode');
        var lbGifHint = document.getElementById('lightboxGifHint');
        var lbBar = document.getElementById('lightboxBar');
        var lbOriginalBtn = document.getElementById('lightboxOriginalBtn');
        var lbState = {
            items: [], index: 0, showBar: false,
            mode: 'preview', previewLoading: false, previewFailed: false,
            originalLoading: false, originalFailed: false,
            seq: 0, originalController: null, originalBlobUrl: '', originalBlobItem: null
        };
        var lbLastFocused = null;

        function lbItem() { return lbState.items[lbState.index] || null; }
        function lbHasOriginal(item) {
            return !!(item && item.original && item.original !== item.preview);
        }
        function lbSetLoading(text) {
            if (!lbLoading) return;
            if (!text) {
                lbLoading.hidden = true;
                return;
            }
            lbLoading.textContent = text;
            lbLoading.hidden = false;
        }
        function lbUpdateChrome() {
            var item = lbItem();
            if (!item) return;
            var total = lbState.items.length;
            var showBar = !!lbState.showBar;
            if (lbBar) lbBar.hidden = !showBar;
            if (lbCounter) {
                lbCounter.hidden = !showBar;
                lbCounter.textContent = (lbState.index + 1) + ' / ' + total;
            }
            if (lbPrev) lbPrev.hidden = !showBar || total <= 1;
            if (lbNext) lbNext.hidden = !showBar || total <= 1;
            if (lbImg) {
                lbImg.alt = item.alt || (showBar ? TF('comments.image_alt', { index: lbState.index + 1 }) : '');
            }
            var label = '';
            var isError = false;
            if (lbState.previewFailed) {
                label = T('comments.viewer_load_failed');
                isError = true;
            } else if (lbState.originalFailed) {
                label = T('comments.viewer_original_failed');
                isError = true;
            } else if (lbState.originalLoading) {
                label = T('comments.viewer_loading_original');
            } else if (lbState.previewLoading) {
                label = T('comments.viewer_loading');
            } else if (lbState.mode === 'original') {
                label = T('comments.viewer_original_loaded');
            } else {
                label = T('comments.viewer_preview');
            }
            if (lbMode) {
                lbMode.hidden = !showBar;
                lbMode.textContent = showBar ? label : '';
                lbMode.classList.toggle('is-error', isError);
            }
            if (lbGifHint) {
                lbGifHint.hidden = !(showBar && item.animated && lbState.mode === 'preview'
                    && !lbState.previewLoading && !lbState.originalLoading
                    && !lbState.previewFailed && !lbState.originalFailed);
            }
            if (lbOriginalBtn) {
                lbOriginalBtn.hidden = !showBar || !lbHasOriginal(item);
                lbOriginalBtn.disabled = lbState.originalLoading || lbState.previewLoading;
                lbOriginalBtn.setAttribute('aria-busy', lbState.originalLoading ? 'true' : 'false');
                lbOriginalBtn.textContent = lbState.originalLoading
                    ? T('comments.viewer_loading_original')
                    : (lbState.mode === 'original' && !lbState.previewLoading
                        ? T('comments.viewer_back_preview')
                        : T('comments.viewer_original'));
            }
        }
        function lbResetOriginal() {
            if (lbState.originalController) {
                try { lbState.originalController.abort(); } catch (err) {}
                lbState.originalController = null;
            }
            if (lbState.originalBlobUrl) {
                try { URL.revokeObjectURL(lbState.originalBlobUrl); } catch (err) {}
                lbState.originalBlobUrl = '';
            }
            lbState.originalBlobItem = null;
            lbState.originalLoading = false;
            lbState.originalFailed = false;
        }
        function lbSetImage(src, kind) {
            var item = lbItem();
            if (!item || !lbImg) return;
            lbState.seq++;
            var seq = lbState.seq;
            lbState.previewFailed = false;
            if (kind === 'original') {
                lbState.previewLoading = false;
                lbSetLoading(T('comments.viewer_loading_original'));
            } else {
                lbState.originalFailed = false;
                lbState.previewLoading = true;
                lbSetLoading(T('comments.viewer_loading'));
            }
            lbImg.classList.add('is-loading');
            lbImg.onload = function () {
                if (seq !== lbState.seq) return;
                lbState.previewLoading = false;
                lbImageLoaded();
            };
            lbImg.onerror = function () {
                if (seq !== lbState.seq) return;
                lbImg.classList.remove('is-loading');
                lbSetLoading('');
                if (kind === 'original') {
                    lbState.mode = 'preview';
                    lbState.originalFailed = true;
                    lbState.previewLoading = false;
                    lbImg.onload = null;
                    lbImg.onerror = null;
                    lbImg.src = item.preview;
                } else {
                    lbState.previewLoading = false;
                    lbState.previewFailed = true;
                }
                lbUpdateChrome();
            };
            lbImg.src = src;
            lbUpdateChrome();
        }
        function lbImageLoaded() {
            lbImg.classList.remove('is-loading');
            lbSetLoading('');
            lbUpdateChrome();
        }
        function lbShowPreview() {
            var item = lbItem();
            if (!item) return;
            if (lbState.originalController) {
                try { lbState.originalController.abort(); } catch (err) {}
                lbState.originalController = null;
            }
            lbState.mode = 'preview';
            lbState.originalLoading = false;
            lbState.originalFailed = false;
            lbSetImage(item.preview, 'preview');
        }
        function lbShowOriginal() {
            var item = lbItem();
            if (!item || !lbHasOriginal(item) || lbState.originalLoading) return;
            if (lbState.mode === 'original' && !lbState.previewLoading) {
                lbShowPreview();
                return;
            }
            if (lbState.originalBlobUrl && lbState.originalBlobItem === item) {
                lbState.mode = 'original';
                lbState.originalFailed = false;
                lbSetImage(lbState.originalBlobUrl, 'original');
                return;
            }
            // Nothing above initiates a request: only this explicit action
            // downloads the untouched original file, into a private blob URL.
            var seq = lbState.seq;
            var controller = typeof AbortController !== 'undefined' ? new AbortController() : null;
            lbState.originalController = controller;
            lbState.originalLoading = true;
            lbState.originalFailed = false;
            lbSetLoading(T('comments.viewer_loading_original'));
            lbUpdateChrome();
            var options = { credentials: 'same-origin' };
            if (controller) options.signal = controller.signal;
            fetch(item.original, options).then(function (res) {
                if (!res.ok) throw new Error('HTTP ' + res.status);
                return res.blob();
            }).then(function (blob) {
                if (seq !== lbState.seq) return;
                if (lbState.originalController === controller) lbState.originalController = null;
                var url = URL.createObjectURL(blob);
                lbState.originalBlobUrl = url;
                lbState.originalBlobItem = item;
                lbState.originalLoading = false;
                lbState.mode = 'original';
                lbSetImage(url, 'original');
            }).catch(function (err) {
                if (err && err.name === 'AbortError') return;
                if (seq !== lbState.seq) return;
                if (lbState.originalController === controller) lbState.originalController = null;
                lbState.originalLoading = false;
                lbState.originalFailed = true;
                lbSetLoading('');
                lbUpdateChrome();
            });
        }
        function lbNavigate(delta) {
            if (lbState.items.length <= 1) return;
            lbResetOriginal();
            lbState.index = (lbState.index + delta + lbState.items.length) % lbState.items.length;
            lbState.mode = 'preview';
            lbState.previewFailed = false;
            lbState.previewLoading = false;
            lbState.originalFailed = false;
            lbState.originalLoading = false;
            lbState.seq++;
            lbUpdateChrome();
            lbSetImage(lbItem().preview, 'preview');
        }
        function lbCloseViewer() {
            if (lightbox.hidden) return;
            lbResetOriginal();
            lbState.seq++;
            lightbox.hidden = true;
            lightbox.setAttribute('aria-hidden', 'true');
            document.body.classList.remove('lightbox-open');
            if (lbImg) {
                lbImg.onload = null;
                lbImg.onerror = null;
                lbImg.removeAttribute('src');
                lbImg.classList.remove('is-loading');
            }
            lbSetLoading('');
            lbState.items = [];
            lbState.showBar = false;
            lbState.mode = 'preview';
            lbState.previewLoading = false;
            lbState.previewFailed = false;
            lbState.originalLoading = false;
            lbState.originalFailed = false;
            var target = lbLastFocused;
            lbLastFocused = null;
            if (target && document.contains(target) && target.focus) {
                target.focus({ preventScroll: true });
            }
        }
        function lbOpen(items, index, trigger, showBar) {
            if (!Array.isArray(items) || !items.length) return;
            items = items.filter(function (item) { return !!(item && item.preview); });
            if (!items.length) return;
            lbResetOriginal();
            lbState.items = items;
            lbState.index = Math.max(0, Math.min(items.length - 1, Number(index) || 0));
            lbState.showBar = !!showBar;
            lbState.mode = 'preview';
            lbState.previewLoading = false;
            lbState.previewFailed = false;
            lbState.originalLoading = false;
            lbState.originalFailed = false;
            lbState.seq++;
            lbLastFocused = trigger || document.activeElement;
            lightbox.hidden = false;
            lightbox.setAttribute('aria-hidden', 'false');
            document.body.classList.add('lightbox-open');
            lbUpdateChrome();
            lbSetImage(lbItem().preview, 'preview');
            if (lbClose) lbClose.focus({ preventScroll: true });
        }

        window.openLightbox = function (src) {
            if (!src) return;
            lbOpen([{ thumb: src, preview: src, original: src }], 0, document.activeElement, false);
        };
        window.openImageGallery = function (items, index, trigger) {
            lbOpen(items, index, trigger, true);
        };

        lightbox.addEventListener('click', function (event) {
            if (event.target.closest && event.target.closest('[data-lightbox-close]')) {
                lbCloseViewer();
            }
        });
        if (lbClose) lbClose.addEventListener('click', function () { lbCloseViewer(); });
        if (lbPrev) lbPrev.addEventListener('click', function () { lbNavigate(-1); });
        if (lbNext) lbNext.addEventListener('click', function () { lbNavigate(1); });
        if (lbOriginalBtn) lbOriginalBtn.addEventListener('click', lbShowOriginal);
        document.addEventListener('keydown', function (event) {
            if (lightbox.hidden) return;
            if (event.key === 'Escape') {
                event.preventDefault();
                event.stopImmediatePropagation();
                lbCloseViewer();
                return;
            }
            if (lbState.showBar && lbState.items.length > 1) {
                if (event.key === 'ArrowLeft') {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    lbNavigate(-1);
                    return;
                }
                if (event.key === 'ArrowRight') {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    lbNavigate(1);
                    return;
                }
            }
            if (event.key !== 'Tab') return;
            var focusables = Array.prototype.slice.call(
                lightbox.querySelectorAll('button:not([hidden]):not([disabled]), a[href]')
            ).filter(function (node) { return node.getClientRects().length > 0; });
            if (!focusables.length) return;
            var first = focusables[0];
            var last = focusables[focusables.length - 1];
            if (event.shiftKey && (document.activeElement === first || !lightbox.contains(document.activeElement))) {
                event.preventDefault();
                last.focus({ preventScroll: true });
            } else if (!event.shiftKey && (document.activeElement === last || !lightbox.contains(document.activeElement))) {
                event.preventDefault();
                first.focus({ preventScroll: true });
            }
        });
    }

    /* account popup: hover opens it; a click pins it until dismissed */
    document.querySelectorAll('.account-menu').forEach(function (menu) {
        var trigger = menu.querySelector('.avatar-trigger');
        var popover = menu.querySelector('.dropdown');
        if (!trigger) return;
        var pinned = false;
        var hovered = false;
        var dismissed = false;
        var profileUser = '';
        var profileBusy = false;

        function fitPopover() {
            if (!popover) return;
            var rect = trigger.getBoundingClientRect();
            popover.style.maxHeight = Math.max(260, Math.floor(window.innerHeight - rect.bottom - 20)) + 'px';
        }
        function setIdentity(user, avatarUrl) {
            var nameEl = menu.querySelector('[data-account-name]');
            var handleEl = menu.querySelector('[data-account-handle]');
            if (nameEl) nameEl.textContent = user || '';
            if (handleEl) handleEl.textContent = user ? '@' + user : '';
            menu.querySelectorAll('[data-account-avatar]').forEach(function (img) {
                if (avatarUrl) img.src = avatarUrl;
                else if (user) img.src = '/avatar/' + encodeURIComponent(user);
            });
        }
        function loadAccountProfile() {
            var user = window.CURRENT_USER || '';
            if (!user || profileBusy || profileUser === user) return;
            profileBusy = true;
            setIdentity(user, '');
            fetch('/api/users/' + encodeURIComponent(user) + '/preview', { headers: { Accept: 'application/json' } })
                .then(function (res) { return res.ok ? res.json() : null; })
                .then(function (data) {
                    profileBusy = false;
                    if (!data || (window.CURRENT_USER || '') !== user) return;
                    profileUser = user;
                    var display = data.display_name || data.username || user;
                    var nameEl = menu.querySelector('[data-account-name]');
                    var handleEl = menu.querySelector('[data-account-handle]');
                    if (nameEl) nameEl.textContent = display;
                    if (handleEl) handleEl.textContent = '@' + (data.username || user);
                    menu.querySelectorAll('[data-account-avatar]').forEach(function (img) {
                        if (data.avatar_url) img.src = data.avatar_url;
                    });
                    var bioEl = menu.querySelector('[data-account-bio]');
                    if (bioEl) {
                        var bio = (data.bio || '').trim();
                        bioEl.textContent = bio;
                        bioEl.hidden = !bio;
                    }
                    var stats = data.stats || {};
                    menu.querySelectorAll('[data-account-stat]').forEach(function (el) {
                        var key = el.getAttribute('data-account-stat');
                        el.textContent = String(stats[key] == null ? 0 : stats[key]);
                    });
                })
                .catch(function () { profileBusy = false; });
        }
        menu._resetAccountProfile = function () { profileUser = ''; profileBusy = false; };
        menu._loadAccountProfile = loadAccountProfile;

        function sync() {
            var open = pinned || (hovered && !dismissed);
            menu.classList.toggle('open', open);
            trigger.setAttribute('aria-expanded', open ? 'true' : 'false');
            if (open) {
                fitPopover();
                loadAccountProfile();
            }
        }
        menu.addEventListener('pointerenter', function (event) {
            if (event.pointerType === 'touch') return;
            hovered = true;
            dismissed = false;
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
                fitPopover();
            }
            sync();
        });
        // Interacting with a control inside pins the card, so a focused
        // control or native colour dialog cannot dismiss it unexpectedly.
        menu.addEventListener('pointerdown', function (event) {
            if (event.target && event.target.closest && event.target.closest('.avatar-trigger')) return;
            if (!menu.contains(event.target)) return;
            pinned = true;
            dismissed = false;
            sync();
        });
        menu.addEventListener('focusout', function (event) {
            if (!menu.contains(event.relatedTarget)) {
                pinned = false;
                dismissed = !hovered;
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
        window.addEventListener('resize', function () {
            if (menu.classList.contains('open')) fitPopover();
        });
    });

    window.refreshAccountIdentity = function (user, avatarUrl) {
        user = user || window.CURRENT_USER || '';
        document.querySelectorAll('[data-account-avatar]').forEach(function (img) {
            if (user) img.src = avatarUrl || ('/avatar/' + encodeURIComponent(user));
        });
        document.querySelectorAll('[data-account-name]').forEach(function (el) {
            if (user) el.textContent = user;
        });
        document.querySelectorAll('[data-account-handle]').forEach(function (el) {
            if (user) el.textContent = '@' + user;
        });
        document.querySelectorAll('.account-menu').forEach(function (menu) {
            if (menu._resetAccountProfile) menu._resetAccountProfile();
        });
        document.querySelectorAll('.account-menu.open').forEach(function (menu) {
            if (menu._loadAccountProfile) menu._loadAccountProfile();
        });
    };

    /* public profile preview: avatars/names open a compact bubble to the upper right of the avatar, bottom-aligned with it */
    var userPreview = document.getElementById('userPreview');
    if (userPreview) {
        var previewCard = userPreview.querySelector('.user-preview-card');
        var previewArrow = document.getElementById('userPreviewArrow');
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
        var previewTrigger = null;
        var previewAnchor = null;
        var previewPositionFrame = 0;
        var previewWatchFrame = 0;
        var previewWatchSig = '';

        function resolvePreviewAnchor(trigger) {
            if (!trigger) return null;
            if (trigger.classList && trigger.classList.contains('user-name-trigger')) {
                var scope = trigger.closest ? trigger.closest('.comment') : null;
                var avatarLink = scope && scope.querySelector('.avatar-link');
                if (avatarLink) return avatarLink.querySelector('img.avatar') || avatarLink;
            }
            var inner = trigger.querySelector ? trigger.querySelector('img.avatar') : null;
            return inner || trigger;
        }

        function closeUserPreview(restoreFocus) {
            if (userPreview.hidden) return;
            previewSeq += 1;
            if (previewRequest && previewRequest.abort) previewRequest.abort();
            previewRequest = null;
            userPreview.hidden = true;
            previewCard.style.left = '';
            previewCard.style.top = '';
            previewCard.removeAttribute('data-placement');
            previewArrow.className = 'user-preview-arrow';
            previewArrow.style.left = '';
            previewArrow.style.top = '';
            if (previewWatchFrame) {
                cancelAnimationFrame(previewWatchFrame);
                previewWatchFrame = 0;
            }
            previewWatchSig = '';
            if (previewTrigger) previewTrigger.setAttribute('aria-expanded', 'false');
            previewTrigger = null;
            previewAnchor = null;
            previewLoading.hidden = true;
            previewBody.hidden = true;
            previewError.hidden = true;
            var target = previewReturnFocus;
            previewReturnFocus = null;
            if (restoreFocus !== false && target && document.contains(target) && target.focus) target.focus({ preventScroll: true });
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

        function positionUserPreview() {
            if (userPreview.hidden || !previewAnchor) return;
            var rect = previewAnchor.getBoundingClientRect();
            var vw = document.documentElement.clientWidth || window.innerWidth;
            var vh = document.documentElement.clientHeight || window.innerHeight;
            var margin = vw <= 420 ? 8 : 12;
            var gap = 12;
            var cardW = previewCard.offsetWidth;
            var cardH = previewCard.offsetHeight;
            if (!cardW || !cardH) return;
            var anchorCX = rect.left + rect.width / 2;
            var anchorCY = rect.top + rect.height / 2;
            var spaceRight = vw - margin - (rect.right + gap);
            var spaceLeft = rect.left - gap - margin;
            var place, x, y, arrowLeft, arrowTop;
            if (spaceRight >= cardW) {
                place = 'right';
            } else if (spaceLeft >= cardW) {
                place = 'left';
            } else {
                var below = vh - margin - (rect.bottom + gap);
                var above = rect.top - gap - margin;
                place = (below >= Math.min(cardH, 200) || below >= above) ? 'below' : 'above';
            }
            if (place === 'right' || place === 'left') {
                x = place === 'right' ? rect.right + gap : rect.left - gap - cardW;
                // Open in the avatar's upper-right (or upper-left when flipped)
                // quadrant: the bubble's bottom edge aligns with the avatar's
                // bottom edge instead of centering beside the avatar.
                y = rect.bottom - cardH;
                y = Math.min(Math.max(y, margin), Math.max(margin, vh - margin - cardH));
                var padY = Math.min(18, Math.max(8, cardH / 2));
                var arrowY = Math.min(Math.max(anchorCY - y, padY), Math.max(padY, cardH - padY));
                arrowLeft = place === 'right' ? x - 12 : x + cardW;
                arrowTop = y + arrowY - 6;
            } else {
                x = anchorCX - cardW / 2;
                x = Math.min(Math.max(x, margin), Math.max(margin, vw - margin - cardW));
                y = place === 'below' ? rect.bottom + gap : rect.top - gap - cardH;
                y = Math.min(Math.max(y, margin), Math.max(margin, vh - margin - cardH));
                var padX = Math.min(18, Math.max(8, cardW / 2));
                var arrowX = Math.min(Math.max(anchorCX - x, padX), Math.max(padX, cardW - padX));
                arrowLeft = x + arrowX - 6;
                arrowTop = place === 'below' ? y - 12 : y + cardH;
            }
            previewCard.style.left = Math.round(x) + 'px';
            previewCard.style.top = Math.round(y) + 'px';
            previewCard.setAttribute('data-placement', place);
            previewArrow.className = 'user-preview-arrow placement-' + place;
            previewArrow.style.left = Math.round(arrowLeft) + 'px';
            previewArrow.style.top = Math.round(arrowTop) + 'px';
        }

        function schedulePreviewPosition() {
            if (userPreview.hidden || previewPositionFrame) return;
            previewPositionFrame = requestAnimationFrame(function () {
                previewPositionFrame = 0;
                positionUserPreview();
            });
        }

        // Keep the bubble glued to the avatar's bottom edge while the page
        // settles (late images/fonts), scrolls or resizes. Scroll/resize events
        // alone miss layout shifts that move the avatar without moving the card.
        function watchPreviewPosition() {
            previewWatchFrame = 0;
            if (userPreview.hidden || !previewAnchor) return;
            var rect = previewAnchor.getBoundingClientRect();
            var sig = [rect.left, rect.top, rect.width, rect.height,
                previewCard.offsetWidth, previewCard.offsetHeight].join('|');
            if (sig !== previewWatchSig) {
                previewWatchSig = sig;
                positionUserPreview();
            }
            previewWatchFrame = requestAnimationFrame(watchPreviewPosition);
        }
        function startPreviewWatch() {
            previewWatchSig = '';
            if (!previewWatchFrame) previewWatchFrame = requestAnimationFrame(watchPreviewPosition);
        }

        function openUserPreview(username, trigger) {
            if (!username) return;
            previewSeq += 1;
            var seq = previewSeq;
            if (previewRequest && previewRequest.abort) previewRequest.abort();
            previewRequest = typeof AbortController !== 'undefined' ? new AbortController() : null;
            previewReturnFocus = trigger || document.activeElement;
            if (previewTrigger && previewTrigger !== trigger) previewTrigger.setAttribute('aria-expanded', 'false');
            previewTrigger = trigger || null;
            if (previewTrigger) {
                previewTrigger.setAttribute('aria-expanded', 'true');
                previewTrigger.setAttribute('aria-controls', 'userPreview');
            }
            previewAnchor = resolvePreviewAnchor(trigger);
            userPreview.hidden = false;
            previewCard.setAttribute('aria-busy', 'true');
            previewCard.setAttribute('aria-label', T('user_preview.dialog_label'));
            previewLoading.hidden = false;
            previewBody.hidden = true;
            previewError.hidden = true;
            previewError.textContent = '';
            positionUserPreview();
            startPreviewWatch();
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
                    positionUserPreview();
                    schedulePreviewPosition();
                })
                .catch(function (err) {
                    if (seq !== previewSeq || (err && err.name === 'AbortError')) return;
                    previewCard.setAttribute('aria-busy', 'false');
                    previewLoading.hidden = true;
                    previewBody.hidden = true;
                    previewError.textContent = (err && err.name !== 'TypeError' && err.message)
                        ? err.message : T('user_preview.load_failed');
                    previewError.hidden = false;
                    positionUserPreview();
                    schedulePreviewPosition();
                });
        }

        document.addEventListener('click', function (event) {
            var trigger = event.target && event.target.closest ? event.target.closest('[data-user-preview]') : null;
            if (trigger && trigger.getAttribute('data-user-preview')) {
                event.preventDefault();
                openUserPreview(trigger.getAttribute('data-user-preview'), trigger);
                return;
            }
            if (!userPreview.hidden && !previewCard.contains(event.target)) closeUserPreview(false);
        });
        userPreview.querySelector('.user-preview-close').addEventListener('click', function () { closeUserPreview(true); });
        previewLink.addEventListener('click', function () { closeUserPreview(true); });
        document.addEventListener('focusin', function (event) {
            if (userPreview.hidden) return;
            if (previewCard.contains(event.target)) return;
            if (previewTrigger && previewTrigger.contains(event.target)) return;
            closeUserPreview(false);
        });
        document.addEventListener('keydown', function (event) {
            if (userPreview.hidden) return;
            if (event.key === 'Escape') {
                event.preventDefault();
                closeUserPreview(true);
                return;
            }
            if (event.key === 'Tab') {
                var focusable = Array.prototype.slice.call(
                    previewCard.querySelectorAll('button:not([disabled]), a[href]')
                ).filter(function (el) { return el.getClientRects().length > 0; });
                if (focusable.length && (
                    (!event.shiftKey && document.activeElement === focusable[focusable.length - 1]) ||
                    (event.shiftKey && document.activeElement === focusable[0])
                )) {
                    // Let the browser move focus naturally to the page, but dismiss the bubble.
                    closeUserPreview(false);
                }
            }
        });
        window.addEventListener('scroll', schedulePreviewPosition, true);
        window.addEventListener('resize', schedulePreviewPosition);
        if (typeof ResizeObserver !== 'undefined') {
            new ResizeObserver(function () {
                if (!userPreview.hidden) schedulePreviewPosition();
            }).observe(previewCard);
        }
        document.querySelectorAll('[data-user-preview]').forEach(function (el) {
            el.setAttribute('aria-expanded', 'false');
            el.setAttribute('aria-controls', 'userPreview');
        });
    }

    /* theme toggle (dark <-> light): guest header button + account popup segments */
    var themeBtn = document.getElementById('themeToggle');
    function isLight() { return document.documentElement.dataset.theme === 'light'; }
    function syncThemeIcon() {
        var light = isLight();
        if (themeBtn) themeBtn.setAttribute('aria-pressed', light ? 'true' : 'false');
        document.querySelectorAll('[data-account-theme]').forEach(function (btn) {
            var active = btn.getAttribute('data-account-theme') === (light ? 'light' : 'dark');
            btn.classList.toggle('is-active', active);
            btn.setAttribute('aria-pressed', active ? 'true' : 'false');
        });
    }
    function reapplyStoredAccent() {
        try {
            var accent = localStorage.getItem('accent');
            if (accent && window.applyAccentTokens) window.applyAccentTokens(accent);
        } catch (e) {}
    }
    function setTheme(theme) {
        document.documentElement.dataset.theme = theme === 'light' ? 'light' : 'dark';
        try { localStorage.setItem('theme', document.documentElement.dataset.theme); } catch (e) {}
        syncThemeIcon();
        reapplyStoredAccent();
    }
    syncThemeIcon();
    if (themeBtn) {
        themeBtn.addEventListener('click', function () {
            setTheme(isLight() ? 'dark' : 'light');
        });
    }
    document.querySelectorAll('[data-account-theme]').forEach(function (btn) {
        btn.addEventListener('click', function () { setTheme(btn.getAttribute('data-account-theme')); });
    });

    /* accent color picker: guest header palette + account popup palette */
    var colorInputs = Array.prototype.slice.call(document.querySelectorAll('#accentPicker, #accountAccentPicker, [data-accent-picker]'));
    function syncAccentSelection(color) {
        var lower = String(color || '').toLowerCase();
        var preset = false;
        document.querySelectorAll('.accent-dot, .account-accent-dot').forEach(function (dot) {
            var active = (dot.getAttribute('data-color') || '').toLowerCase() === lower;
            if (active) preset = true;
            dot.classList.toggle('is-selected', active);
            dot.setAttribute('aria-pressed', active ? 'true' : 'false');
        });
        document.querySelectorAll('.account-accent-custom').forEach(function (el) {
            el.classList.toggle('is-selected', !preset);
        });
    }
    function applyAccent(color) {
        if (!/^#[0-9a-fA-F]{6}$/.test(color)) return;
        document.documentElement.style.setProperty('--accent', color);
        if (window.applyAccentTokens) window.applyAccentTokens(color);
        try { localStorage.setItem('accent', color); } catch (e) {}
        colorInputs.forEach(function (input) { if (input.type === 'color') input.value = color; });
        syncAccentSelection(color);
    }
    var initialAccent = '#fb7299';
    try {
        var savedAccent = localStorage.getItem('accent');
        if (savedAccent && /^#[0-9a-fA-F]{6}$/.test(savedAccent)) initialAccent = savedAccent;
    } catch (e) {}
    colorInputs.forEach(function (input) {
        input.value = initialAccent;
        input.addEventListener('input', function () { applyAccent(input.value); });
    });
    document.querySelectorAll('.accent-dot, .account-accent-dot').forEach(function (dot) {
        dot.addEventListener('click', function () { applyAccent(dot.dataset.color); });
    });
    syncAccentSelection(initialAccent);

    /* in-place auth modal: log in or sign up without a page reload or media pause */
    (function initAuthModal() {
        var modal = document.getElementById('loginModal');
        if (!modal) return;
        var dialog = modal.querySelector('.login-dialog');
        var titleEl = document.getElementById('loginModalTitle');
        var hintEl = document.getElementById('loginModalHint');
        var closeBtn = modal.querySelector('.login-dialog-close');
        var contextEl = document.getElementById('loginModalContext');
        var loginForm = document.getElementById('loginModalForm');
        var loginUsername = document.getElementById('loginModalUsername');
        var loginPassword = document.getElementById('loginModalPassword');
        var loginError = document.getElementById('loginModalError');
        var loginSubmit = document.getElementById('loginModalSubmit');
        var registerForm = document.getElementById('registerModalForm');
        var registerUsername = document.getElementById('registerModalUsername');
        var registerEmail = document.getElementById('registerModalEmail');
        var registerPassword = document.getElementById('registerModalPassword');
        var registerRepassword = document.getElementById('registerModalRepassword');
        var registerError = document.getElementById('registerModalError');
        var registerSubmit = document.getElementById('registerModalSubmit');
        var loginSwitch = document.getElementById('loginModalSwitch');
        var registerSwitch = document.getElementById('registerModalSwitch');
        if (!dialog || !contextEl || !loginForm || !loginUsername || !loginPassword || !loginSubmit
            || !registerForm || !registerUsername || !registerEmail || !registerPassword
            || !registerRepassword || !registerSubmit) return;
        var loginSubmitLabel = loginSubmit.textContent;
        var registerSubmitLabel = registerSubmit.textContent;
        var open = false;
        var busy = false;
        var mode = 'login';
        var returnFocus = null;
        var pendingSuccess = null;
        var modeCopy = {
            login: {
                titleKey: 'auth.modal_title', titleFallback: 'Log in to MikuFans',
                hintKey: 'auth.modal_hint', hintFallback: 'Log in right here without reloading the page — your video keeps playing.',
                closeKey: 'auth.modal_close', closeFallback: 'Close login dialog'
            },
            register: {
                titleKey: 'auth.modal_register_title', titleFallback: 'Sign up for MikuFans',
                hintKey: 'auth.modal_register_hint', hintFallback: 'Sign up right here without reloading the page — you will be signed in automatically and your video keeps playing.',
                closeKey: 'auth.modal_register_close', closeFallback: 'Close sign-up dialog'
            }
        };

        function showError(which, message) {
            var el = which === 'register' ? registerError : loginError;
            if (!el) return;
            el.textContent = message || '';
            el.hidden = !message;
        }
        function clearErrors() {
            showError('login', '');
            showError('register', '');
        }
        function clearRegisterFields() {
            registerUsername.value = '';
            registerEmail.value = '';
            registerPassword.value = '';
            registerRepassword.value = '';
        }
        function clearPasswords() {
            loginPassword.value = '';
            registerPassword.value = '';
            registerRepassword.value = '';
        }
        function showToast(message) {
            var host = document.querySelector('.toasts');
            if (!host) {
                host = document.createElement('div');
                host.className = 'toasts';
                document.body.appendChild(host);
            }
            var toast = document.createElement('div');
            toast.className = 'toast';
            toast.textContent = message;
            host.appendChild(toast);
            window.setTimeout(function () { toast.classList.add('hide'); }, 4500);
            window.setTimeout(function () { if (toast.parentNode) toast.parentNode.removeChild(toast); }, 5200);
        }
        function focusFirstField() {
            if (mode === 'register') {
                if (!registerUsername.value.trim()) { registerUsername.focus(); return; }
                if (!registerEmail.value.trim()) { registerEmail.focus(); return; }
                if (!registerPassword.value) { registerPassword.focus(); return; }
                if (!registerRepassword.value) { registerRepassword.focus(); return; }
                registerSubmit.focus();
                return;
            }
            if (loginUsername && !loginUsername.value.trim()) loginUsername.focus();
            else if (loginPassword) { loginPassword.focus(); loginPassword.select(); }
            else if (dialog) dialog.focus();
        }
        function setMode(next, focusAfter, carryUsername) {
            mode = next === 'register' ? 'register' : 'login';
            modal.setAttribute('data-auth-mode', mode);
            var copy = modeCopy[mode];
            if (titleEl) titleEl.textContent = T(copy.titleKey, copy.titleFallback);
            if (hintEl) hintEl.textContent = T(copy.hintKey, copy.hintFallback);
            if (closeBtn) closeBtn.setAttribute('aria-label', T(copy.closeKey, copy.closeFallback));
            loginForm.hidden = mode !== 'login';
            registerForm.hidden = mode !== 'register';
            if (loginSwitch) loginSwitch.hidden = mode !== 'login';
            if (registerSwitch) registerSwitch.hidden = mode !== 'register';
            clearErrors();
            if (carryUsername) {
                if (mode === 'register' && !registerUsername.value.trim() && loginUsername.value.trim()) {
                    registerUsername.value = loginUsername.value.trim();
                } else if (mode === 'login' && !loginUsername.value.trim() && registerUsername.value.trim()) {
                    loginUsername.value = registerUsername.value.trim();
                }
            }
            if (focusAfter) focusFirstField();
        }
        function resetSubmitLabels() {
            loginSubmit.textContent = loginSubmitLabel;
            registerSubmit.textContent = registerSubmitLabel;
            loginSubmit.disabled = false;
            registerSubmit.disabled = false;
        }
        function closeModal(restore) {
            if (!open || busy) return;
            open = false;
            modal.hidden = true;
            pendingSuccess = null;
            clearErrors();
            clearPasswords();
            clearRegisterFields();
            var target = returnFocus;
            returnFocus = null;
            if (restore !== false) {
                if (target && document.contains(target) && target.getClientRects().length) {
                    target.focus({ preventScroll: true });
                } else {
                    var avatar = document.querySelector('#navUser:not([hidden]) .avatar-trigger');
                    if (avatar) avatar.focus({ preventScroll: true });
                }
            }
        }
        function openModal(options) {
            options = options || {};
            if (open) {
                if (options.mode && options.mode !== mode && !busy) switchMode(options.mode);
                return;
            }
            returnFocus = options.trigger || document.activeElement || null;
            pendingSuccess = typeof options.onSuccess === 'function' ? options.onSuccess : null;
            contextEl.textContent = options.message || '';
            contextEl.hidden = !options.message;
            clearErrors();
            clearPasswords();
            clearRegisterFields();
            if (options.mode === 'register') {
                loginUsername.value = '';
                setMode('register', false, false);
            } else {
                setMode('login', false, false);
            }
            modal.hidden = false;
            open = true;
            window.setTimeout(function () { if (open) focusFirstField(); }, 0);
        }
        function applyLoggedIn(user, avatarUrl, registered) {
            window.CURRENT_USER = user;
            var guestNav = document.getElementById('navGuest');
            var userNav = document.getElementById('navUser');
            var guestSettings = document.getElementById('guestSettings');
            if (guestNav) guestNav.hidden = true;
            if (guestSettings) guestSettings.hidden = true;
            if (userNav) {
                userNav.hidden = false;
                userNav.querySelectorAll('[data-auth-avatar]').forEach(function (img) {
                    if (avatarUrl) img.src = avatarUrl;
                    else img.src = '/avatar/' + encodeURIComponent(user);
                });
                var trigger = userNav.querySelector('.avatar-trigger');
                if (trigger) trigger.setAttribute('aria-label', T('nav.account_menu') + ' — ' + user);
            }
            if (window.refreshAccountIdentity) window.refreshAccountIdentity(user, avatarUrl);
            document.dispatchEvent(new CustomEvent('auth:login', { detail: { user: user, avatarUrl: avatarUrl, registered: !!registered } }));
            showToast(registered ? TF('flash.reg_success', { name: user }) : TF('flash.welcome', { name: user }));
        }
        function finishAuth(data, fallbackUser, registered) {
            var user = (data && data.user) || fallbackUser || '';
            var avatarUrl = (data && data.avatar_url) || ('/avatar/' + encodeURIComponent(user));
            var callback = pendingSuccess;
            pendingSuccess = null;
            busy = false;
            resetSubmitLabels();
            applyLoggedIn(user, avatarUrl, registered);
            closeModal(true);
            if (callback) {
                try { callback(user); } catch (err) { console.error(err); }
            }
            if (location.pathname === '/login' || location.pathname === '/register') {
                location.assign('/');
            }
        }
        function switchMode(next) {
            if (!open || busy) return;
            var target = next === 'register' ? 'register' : 'login';
            if (target === mode) return;
            setMode(target, true, true);
        }
        window.openLoginModal = function (options) {
            options = Object.assign({}, options || {});
            options.mode = 'login';
            openModal(options);
        };
        window.openRegisterModal = function (options) {
            options = Object.assign({}, options || {});
            options.mode = 'register';
            openModal(options);
        };
        window.closeLoginModal = function () { closeModal(true); };

        modal.querySelectorAll('[data-login-close]').forEach(function (el) {
            el.addEventListener('click', function () { closeModal(true); });
        });
        modal.querySelectorAll('[data-auth-switch]').forEach(function (el) {
            el.addEventListener('click', function (event) {
                if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
                event.preventDefault();
                if (!open || busy) return;
                switchMode(el.getAttribute('data-auth-switch'));
            });
        });
        modal.addEventListener('keydown', function (event) {
            if (!open) return;
            if (event.key === 'Escape') {
                event.preventDefault();
                event.stopPropagation();
                closeModal(true);
                return;
            }
            if (event.key !== 'Tab') return;
            var focusable = Array.prototype.slice.call(
                dialog.querySelectorAll('button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])')
            ).filter(function (el) { return el.getClientRects().length > 0; });
            if (!focusable.length) { event.preventDefault(); return; }
            var first = focusable[0];
            var last = focusable[focusable.length - 1];
            if (event.shiftKey && (document.activeElement === first || !dialog.contains(document.activeElement))) {
                event.preventDefault();
                last.focus();
            } else if (!event.shiftKey && (document.activeElement === last || !dialog.contains(document.activeElement))) {
                event.preventDefault();
                first.focus();
            }
        });
        // Focus moves into the dialog on the next tick; Escape must close the
        // modal even if the key is pressed before that focus handoff happens.
        document.addEventListener('keydown', function (event) {
            if (!open || event.key !== 'Escape' || event.defaultPrevented) return;
            if (modal.contains(event.target)) return;
            event.preventDefault();
            closeModal(true);
        });
        loginForm.addEventListener('submit', async function (event) {
            event.preventDefault();
            if (busy) return;
            var username = loginUsername.value.trim();
            var password = loginPassword.value;
            if (!username || !password) {
                showError('login', T('auth.modal_required'));
                (username ? loginPassword : loginUsername).focus();
                return;
            }
            busy = true;
            loginSubmit.disabled = true;
            registerSubmit.disabled = true;
            loginSubmit.textContent = T('auth.modal_submitting');
            showError('login', '');
            try {
                var body = new URLSearchParams();
                body.set('username', username);
                body.set('password', password);
                var res = await fetch('/login', {
                    method: 'POST',
                    headers: { 'Accept': 'application/json', 'Content-Type': 'application/x-www-form-urlencoded' },
                    body: body.toString()
                });
                var data = await res.json().catch(function () { return {}; });
                if (!res.ok) {
                    busy = false;
                    resetSubmitLabels();
                    showError('login', data.error || T('flash.invalid_login'));
                    loginPassword.focus();
                    loginPassword.select();
                    return;
                }
                finishAuth(data, username, false);
            } catch (err) {
                busy = false;
                resetSubmitLabels();
                showError('login', T('auth.modal_network_error'));
            }
        });
        registerForm.addEventListener('submit', async function (event) {
            event.preventDefault();
            if (busy) return;
            var username = registerUsername.value.trim();
            var email = registerEmail.value.trim();
            var password = registerPassword.value;
            var repassword = registerRepassword.value;
            if (!username || !email || !password || !repassword) {
                showError('register', T('auth.modal_register_required'));
                if (!username) registerUsername.focus();
                else if (!email) registerEmail.focus();
                else if (!password) registerPassword.focus();
                else registerRepassword.focus();
                return;
            }
            if (!/^[\w.-]{3,32}$/.test(username)) {
                showError('register', T('flash.reg_bad_username'));
                registerUsername.focus();
                registerUsername.select();
                return;
            }
            if (email.length > 254 || !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) {
                showError('register', T('flash.reg_bad_email'));
                registerEmail.focus();
                registerEmail.select();
                return;
            }
            if (password.length < 6) {
                showError('register', T('flash.reg_short_pw'));
                registerPassword.focus();
                registerPassword.select();
                return;
            }
            if (password !== repassword) {
                showError('register', T('flash.reg_mismatch'));
                registerRepassword.focus();
                registerRepassword.select();
                return;
            }
            busy = true;
            loginSubmit.disabled = true;
            registerSubmit.disabled = true;
            registerSubmit.textContent = T('auth.modal_register_submitting');
            showError('register', '');
            try {
                var body = new URLSearchParams();
                body.set('username', username);
                body.set('email', email);
                body.set('password', password);
                body.set('repassword', repassword);
                var res = await fetch('/register', {
                    method: 'POST',
                    headers: { 'Accept': 'application/json', 'Content-Type': 'application/x-www-form-urlencoded' },
                    body: body.toString()
                });
                var data = await res.json().catch(function () { return {}; });
                if (!res.ok) {
                    busy = false;
                    resetSubmitLabels();
                    showError('register', data.error || T('flash.reg_failed'));
                    var fieldInput = data.field === 'email' ? registerEmail
                        : data.field === 'password' ? registerPassword
                            : data.field === 'repassword' ? registerRepassword
                                : registerUsername;
                    if (fieldInput) {
                        fieldInput.focus();
                        if (fieldInput.select) fieldInput.select();
                    }
                    return;
                }
                finishAuth(data, username, true);
            } catch (err) {
                busy = false;
                resetSubmitLabels();
                showError('register', T('auth.modal_network_error'));
            }
        });
        document.addEventListener('click', function (event) {
            var trigger = event.target && event.target.closest ? event.target.closest('[data-login-open], [data-register-open]') : null;
            if (!trigger) return;
            if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
            if (trigger.tagName === 'A' && trigger.target === '_blank') return;
            event.preventDefault();
            var wantsRegister = trigger.hasAttribute('data-register-open') && !trigger.hasAttribute('data-login-open');
            var focusId = trigger.getAttribute(wantsRegister ? 'data-register-focus' : 'data-login-focus');
            var message = trigger.getAttribute(wantsRegister ? 'data-register-message' : 'data-login-message') || '';
            openModal({
                mode: wantsRegister ? 'register' : 'login',
                trigger: trigger,
                message: message,
                onSuccess: focusId ? function () {
                    var el = document.getElementById(focusId);
                    if (el) el.focus({ preventScroll: true });
                } : null
            });
        });
    })();
});

/* Shared tag-style editor for blocked words. The caller decides where the
   serialized list is stored; both player editors use it so danmaku and comment
   filters share the same Enter-to-chip, paste, duplicate and removal behavior. */
window.initBlockedWordsEditor = function (options) {
    options = options || {};
    var chipsEl = options.chips, inputEl = options.input, addBtn = options.addBtn;
    if (!chipsEl || !inputEl) return null;
    var words = [];
    var MAX_WORDS = options.maxWords || 100;
    var MAX_WORD_CHARS = options.maxChars || 80;
    var MAX_TOTAL = options.maxTotal || 2000;
    var composing = false;

    function normalize(raw) {
        var word = String(raw == null ? '' : raw).replace(/\s+/g, ' ').trim();
        if (!word) return '';
        return Array.from(word).slice(0, MAX_WORD_CHARS).join('');
    }
    function split(raw) {
        return String(raw == null ? '' : raw).split(/[\n\r,，;；]+/).map(normalize).filter(Boolean);
    }
    function hasWord(word) {
        var lower = word.toLowerCase();
        return words.some(function (existing) { return existing.toLowerCase() === lower; });
    }
    function emit() {
        if (typeof options.onChange === 'function') options.onChange(words.slice(), words.join('\n'));
    }
    function render() {
        chipsEl.textContent = '';
        words.forEach(function (word, index) {
            var chip = document.createElement('span');
            chip.className = 'tag-chip editable blocked-chip';
            chip.setAttribute('role', 'listitem');
            chip.setAttribute('data-blocked-chip', '');
            chip.setAttribute('data-word', word);
            var label = document.createElement('span');
            label.className = 'blocked-chip-text';
            label.textContent = word;
            var remove = document.createElement('button');
            remove.type = 'button';
            remove.className = 'tag-remove';
            remove.setAttribute('data-blocked-remove', '');
            remove.setAttribute('aria-label', options.removeAria ? options.removeAria(word) : word);
            remove.textContent = '×';
            remove.addEventListener('click', function (event) {
                // Removing a chip re-renders the list and detaches this button.
                // Stop the click here so document-level "outside click" handlers
                // do not mistake the detached target for a click outside the popup.
                event.stopPropagation();
                if (index < 0 || index >= words.length) return;
                words.splice(index, 1);
                render();
                emit();
                inputEl.focus({ preventScroll: true });
            });
            chip.appendChild(label);
            chip.appendChild(remove);
            chipsEl.appendChild(chip);
        });
        chipsEl.hidden = words.length === 0;
    }
    function addFromRaw(raw) {
        var added = false;
        split(raw).forEach(function (word) {
            if (!word || hasWord(word) || words.length >= MAX_WORDS) return;
            var next = words.concat([word]);
            if (next.join('\n').length > MAX_TOTAL) return;
            words = next;
            added = true;
        });
        if (added) {
            render();
            emit();
        }
        return added;
    }
    function commitPending() {
        var raw = inputEl.value;
        if (!raw || !raw.trim()) {
            inputEl.value = '';
            return false;
        }
        inputEl.value = '';
        return addFromRaw(raw);
    }
    function setValue(raw, silent) {
        words = [];
        split(raw).forEach(function (word) {
            if (!word || hasWord(word) || words.length >= MAX_WORDS) return;
            var next = words.concat([word]);
            if (next.join('\n').length > MAX_TOTAL) return;
            words = next;
        });
        inputEl.value = '';
        render();
        if (!silent) emit();
    }
    function clear(silent) {
        words = [];
        inputEl.value = '';
        render();
        if (!silent) emit();
    }

    inputEl.addEventListener('keydown', function (event) {
        if (event.isComposing || event.keyCode === 229) return;
        if (event.key === 'Enter' || event.key === ',' || event.key === '，' || event.key === ';' || event.key === '；') {
            event.preventDefault();
            event.stopPropagation();
            commitPending();
            return;
        }
        if (event.key === 'Backspace' && !inputEl.value && words.length) {
            event.preventDefault();
            words.pop();
            render();
            emit();
        }
    });
    inputEl.addEventListener('compositionstart', function () { composing = true; });
    inputEl.addEventListener('compositionend', function () { composing = false; });
    inputEl.addEventListener('paste', function (event) {
        if (composing) return;
        var text = event.clipboardData && event.clipboardData.getData ? event.clipboardData.getData('text') : '';
        if (!text) return;
        if (/[\n\r,，;；]/.test(text) || text.trim() !== text) {
            event.preventDefault();
            var pending = inputEl.value;
            inputEl.value = '';
            addFromRaw(pending + '\n' + text);
        }
    });
    if (addBtn) {
        addBtn.addEventListener('click', function () {
            commitPending();
            inputEl.focus({ preventScroll: true });
        });
    }
    setValue(options.initial || '', true);
    return {
        setValue: setValue,
        clear: clear,
        commitPending: commitPending,
        getWords: function () { return words.slice(); },
        focus: function () { inputEl.focus({ preventScroll: true }); }
    };
};

/* Small top-center toast usable from any page-level helper. */
window.showAppToast = function (message, isError) {
    if (!message) return;
    var host = document.querySelector('.toasts');
    if (!host) {
        host = document.createElement('div');
        host.className = 'toasts';
        document.body.appendChild(host);
    }
    var toast = document.createElement('div');
    toast.className = 'toast' + (isError ? ' error' : '');
    toast.textContent = message;
    host.appendChild(toast);
    window.setTimeout(function () { toast.classList.add('hide'); }, 4500);
    window.setTimeout(function () { if (toast.parentNode) toast.parentNode.removeChild(toast); }, 5200);
};

/* Drag an image onto the top-right header avatar to change it. On the profile
   page this routes into the same avatar crop dialog; elsewhere a quick upload
   is sent straight to the normalizing avatar endpoint. */
(function initHeaderAvatarDragDrop() {
    function bindHeaderAvatarDrop() {
        var trigger = document.querySelector('#navUser .avatar-trigger');
        if (!trigger || trigger.dataset.avatarDropReady === '1') return;
        trigger.dataset.avatarDropReady = '1';
        var depth = 0;
        function hasFiles(event) {
            var dt = event.dataTransfer;
            if (!dt || !dt.types) return false;
            for (var i = 0; i < dt.types.length; i++) {
                if (dt.types[i] === 'Files') return true;
            }
            return false;
        }
        function clear() {
            depth = 0;
            trigger.classList.remove('avatar-drop-over');
        }
        function toastError(key) {
            if (window.showAppToast) window.showAppToast(window.T(key), true);
        }
        trigger.addEventListener('dragenter', function (event) {
            if (!hasFiles(event) || trigger.classList.contains('avatar-uploading')) return;
            event.preventDefault();
            depth += 1;
            trigger.classList.add('avatar-drop-over');
        });
        trigger.addEventListener('dragover', function (event) {
            if (!hasFiles(event) || trigger.classList.contains('avatar-uploading')) return;
            event.preventDefault();
            event.stopPropagation();
            try { event.dataTransfer.dropEffect = 'copy'; } catch (err) {}
            trigger.classList.add('avatar-drop-over');
        });
        trigger.addEventListener('dragleave', function () {
            depth = Math.max(0, depth - 1);
            if (depth === 0) trigger.classList.remove('avatar-drop-over');
        });
        trigger.addEventListener('drop', function (event) {
            if (!hasFiles(event)) return;
            event.preventDefault();
            event.stopPropagation();
            clear();
            if (trigger.classList.contains('avatar-uploading')) return;
            var files = event.dataTransfer.files;
            if (!files || files.length !== 1) {
                toastError('profile.choose_image');
                return;
            }
            var file = files[0];
            if (window.profileAvatarDropHandler) {
                window.profileAvatarDropHandler(file);
                return;
            }
            if (window.openGlobalAvatarCropper) {
                window.openGlobalAvatarCropper(file, trigger);
                return;
            }
            toastError('profile.avatar_failed');
        });
        window.addEventListener('blur', clear);
    }
    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', bindHeaderAvatarDrop);
    } else {
        bindHeaderAvatarDrop();
    }
})();

/* Update every visible/known avatar after a successful header upload. */
window.applyUploadedAvatar = function (url) {
    if (!url) return;
    document.querySelectorAll('[data-auth-avatar]').forEach(function (img) { img.src = url; });
    if (window.refreshAccountIdentity) {
        window.refreshAccountIdentity(window.CURRENT_USER || '', url);
    }
};

/* Global avatar cropper used when an image is dropped on the top-right avatar
   outside the profile page. Mirrors the profile-page crop dialog: square
   preview, drag/keyboard positioning, 1x-3x zoom, reset, cancel and save. */
(function initGlobalAvatarCropper() {
    function bindGlobalAvatarCropper() {
        var modal = document.getElementById('globalAvatarModal');
        if (!modal || modal.dataset.cropReady === '1') return;
        modal.dataset.cropReady = '1';
        var canvas = document.getElementById('globalCropCanvas');
        var zoom = document.getElementById('globalCropZoom');
        var resetBtn = document.getElementById('globalCropReset');
        var applyBtn = document.getElementById('globalCropApply');
        var statusEl = document.getElementById('globalCropStatus');
        if (!canvas || !zoom || !resetBtn || !applyBtn) return;
        var MAX_BYTES = 20 * 1024 * 1024;
        var MAX_PIXELS = 60000000;
        var OUTPUT = 512;
        var image = null;
        var objectURL = '';
        var state = { zoom: 1, x: 0, y: 0 };
        var dragging = false;
        var pointerId = null;
        var lastX = 0, lastY = 0;
        var saving = false;
        var returnFocus = null;

        function txt(key) { return window.T ? window.T(key) : key; }
        function toast(key, isError) {
            if (window.showAppToast) window.showAppToast(txt(key), isError);
        }
        function setStatus(text, kind) {
            if (!statusEl) return;
            statusEl.textContent = text || '';
            statusEl.classList.remove('is-success', 'is-error');
            if (kind === 'success' || kind === 'error') statusEl.classList.add('is-' + kind);
        }
        function dims() {
            if (!image) return { w: 1, h: 1 };
            var aspect = image.naturalWidth / image.naturalHeight;
            var baseW = aspect >= 1 ? aspect : 1;
            var baseH = aspect >= 1 ? 1 : 1 / aspect;
            return { w: baseW * state.zoom, h: baseH * state.zoom };
        }
        function clamp() {
            var d = dims();
            var maxX = Math.max(0, (d.w - 1) / 2);
            var maxY = Math.max(0, (d.h - 1) / 2);
            state.x = Math.max(-maxX, Math.min(maxX, state.x));
            state.y = Math.max(-maxY, Math.min(maxY, state.y));
        }
        function draw(ctx, size) {
            var d = dims();
            ctx.save();
            ctx.setTransform(1, 0, 0, 1, 0, 0);
            ctx.clearRect(0, 0, size, size);
            ctx.setTransform(size, 0, 0, size, 0, 0);
            ctx.imageSmoothingEnabled = true;
            ctx.imageSmoothingQuality = 'high';
            ctx.drawImage(image, 0.5 + state.x - d.w / 2, 0.5 + state.y - d.h / 2, d.w, d.h);
            ctx.restore();
        }
        function render() {
            if (!image) return;
            clamp();
            var ctx = canvas.getContext('2d');
            if (!ctx) { setStatus(txt('profile.avatar_unreadable'), 'error'); return; }
            draw(ctx, canvas.width);
        }
        function reset() {
            state = { zoom: 1, x: 0, y: 0 };
            zoom.value = '1';
            render();
        }
        function release() {
            if (objectURL) {
                URL.revokeObjectURL(objectURL);
                objectURL = '';
            }
            image = null;
            dragging = false;
            pointerId = null;
        }
        function unlockBodyIfIdle() {
            if (!document.querySelector('.avatar-modal:not([hidden]), .profile-dialog-modal:not([hidden])')) {
                document.body.classList.remove('profile-modal-open');
            }
        }
        function close(restore) {
            if (modal.hidden) return;
            modal.hidden = true;
            release();
            unlockBodyIfIdle();
            var target = returnFocus;
            returnFocus = null;
            if (restore && target && document.contains(target) && target.focus) {
                target.focus({ preventScroll: true });
            }
        }
        window.openGlobalAvatarCropper = function (file, opener) {
            if (!file || saving) return;
            setStatus('', '');
            var allowed = /^image\/(png|jpeg|jpg|gif|webp)$/i.test(file.type || '')
                || (!file.type && /\.(png|jpe?g|gif|webp)$/i.test(file.name || ''));
            if (!allowed) { toast('profile.avatar_unsupported', true); return; }
            if (file.size > MAX_BYTES) { toast('profile.avatar_too_large', true); return; }
            var url = URL.createObjectURL(file);
            var img = new Image();
            img.onload = function () {
                if (!img.naturalWidth || !img.naturalHeight || img.naturalWidth * img.naturalHeight > MAX_PIXELS) {
                    URL.revokeObjectURL(url);
                    toast('profile.avatar_unreadable', true);
                    return;
                }
                image = img;
                objectURL = url;
                state = { zoom: 1, x: 0, y: 0 };
                zoom.value = '1';
                returnFocus = opener || document.activeElement || null;
                modal.hidden = false;
                document.body.classList.add('profile-modal-open');
                render();
                canvas.focus({ preventScroll: true });
            };
            img.onerror = function () {
                URL.revokeObjectURL(url);
                toast('profile.avatar_unreadable', true);
            };
            img.src = url;
        };

        zoom.addEventListener('input', function () {
            var value = parseFloat(zoom.value);
            state.zoom = Math.max(1, Math.min(3, isFinite(value) ? value : 1));
            render();
        });
        resetBtn.addEventListener('click', reset);
        canvas.addEventListener('pointerdown', function (event) {
            if (!image || saving || (event.pointerType === 'mouse' && event.button !== 0)) return;
            event.preventDefault();
            dragging = true;
            pointerId = event.pointerId;
            lastX = event.clientX;
            lastY = event.clientY;
            if (canvas.setPointerCapture) {
                try { canvas.setPointerCapture(event.pointerId); } catch (err) {}
            }
            canvas.focus({ preventScroll: true });
        });
        canvas.addEventListener('pointermove', function (event) {
            if (!dragging || event.pointerId !== pointerId || !image) return;
            var rect = canvas.getBoundingClientRect();
            if (!rect.width || !rect.height) return;
            state.x += (event.clientX - lastX) / rect.width;
            state.y += (event.clientY - lastY) / rect.height;
            lastX = event.clientX;
            lastY = event.clientY;
            render();
        });
        function endDrag(event) {
            if (!dragging || (event && pointerId !== null && event.pointerId !== pointerId)) return;
            dragging = false;
            if (canvas.releasePointerCapture && pointerId !== null) {
                try { canvas.releasePointerCapture(pointerId); } catch (err) {}
            }
            pointerId = null;
        }
        canvas.addEventListener('pointerup', endDrag);
        canvas.addEventListener('pointercancel', endDrag);
        canvas.addEventListener('lostpointercapture', function () { dragging = false; pointerId = null; });
        canvas.addEventListener('keydown', function (event) {
            if (!image || saving) return;
            var step = event.shiftKey ? 0.08 : 0.025;
            var handled = true;
            if (event.key === 'ArrowLeft') state.x -= step;
            else if (event.key === 'ArrowRight') state.x += step;
            else if (event.key === 'ArrowUp') state.y -= step;
            else if (event.key === 'ArrowDown') state.y += step;
            else handled = false;
            if (handled) { event.preventDefault(); render(); }
        });
        modal.querySelectorAll('[data-global-avatar-cancel]').forEach(function (el) {
            el.addEventListener('click', function () { close(true); });
        });
        document.addEventListener('keydown', function (event) {
            if (modal.hidden) return;
            if (event.key === 'Escape') {
                event.preventDefault();
                event.stopPropagation();
                close(true);
                return;
            }
            if (event.key !== 'Tab') return;
            var focusable = Array.prototype.slice.call(
                modal.querySelectorAll('button:not([disabled]), input:not([disabled]), [tabindex="0"]')
            ).filter(function (el) { return el.getClientRects().length > 0; });
            if (!focusable.length) return;
            var first = focusable[0], last = focusable[focusable.length - 1];
            if (event.shiftKey && (document.activeElement === first || !modal.contains(document.activeElement))) {
                event.preventDefault();
                last.focus();
            } else if (!event.shiftKey && (document.activeElement === last || !modal.contains(document.activeElement))) {
                event.preventDefault();
                first.focus();
            }
        });
        applyBtn.addEventListener('click', async function () {
            if (!image || saving) return;
            saving = true;
            applyBtn.disabled = true;
            setStatus(txt('profile.saving_avatar'), '');
            try {
                var output = document.createElement('canvas');
                output.width = OUTPUT;
                output.height = OUTPUT;
                var ctx = output.getContext('2d');
                if (!ctx) throw new Error(txt('profile.avatar_unreadable'));
                draw(ctx, OUTPUT);
                var blob = await new Promise(function (resolve) { output.toBlob(resolve, 'image/png'); });
                if (!blob) throw new Error(txt('profile.avatar_failed'));
                var form = new FormData();
                form.append('avatar', blob, 'avatar.png');
                var response = await fetch('/api/profile/avatar', {
                    method: 'POST',
                    body: form,
                    credentials: 'same-origin',
                    headers: { 'Accept': 'application/json' }
                });
                var data = null;
                try { data = await response.json(); } catch (err) {}
                if (!response.ok) throw new Error((data && data.error) || txt('profile.avatar_failed'));
                if (window.applyUploadedAvatar) window.applyUploadedAvatar(data && data.avatar_url);
                close(true);
                if (window.showAppToast) window.showAppToast(txt('profile.avatar_saved'), false);
            } catch (err) {
                setStatus((err && err.message) || txt('profile.avatar_failed'), 'error');
            } finally {
                saving = false;
                applyBtn.disabled = false;
            }
        });
    }
    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', bindGlobalAvatarCropper);
    } else {
        bindGlobalAvatarCropper();
    }
})();
