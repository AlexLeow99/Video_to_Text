/* Scroll-away mini player: once the video's original slot is fully hidden
   behind the sticky header, the same player element becomes a draggable
   fixed window. Reusing the node keeps playback, subtitles and the danmaku
   engine alive without a second video stream. */
(function initVideoMiniPlayer() {
    'use strict';

    var video = window.VideoStage ? window.VideoStage.video : document.getElementById('video');
    var playerWrap = document.querySelector('.player-wrap');
    var spacer = document.getElementById('playerMiniSpacer');
    var miniUi = document.getElementById('miniPlayerUi');
    var miniActions = document.getElementById('miniPlayerActions');
    var miniPlayBtn = document.getElementById('miniPlayBtn');
    var miniRestoreBtn = document.getElementById('miniRestoreBtn');
    var miniCloseBtn = document.getElementById('miniCloseBtn');
    var videoControls = document.getElementById('videoControls');
    if (!video || !playerWrap || !spacer || !miniUi || !miniActions || !miniPlayBtn || !miniRestoreBtn || !miniCloseBtn || !videoControls) return;

    var studio = document.getElementById('danmakuStudio');
    var headerEl = document.querySelector('.site-header');
    var mobileNav = document.getElementById('watchMobileNav');
    var DRAG_THRESHOLD = 6;
    var EXIT_HYSTERESIS = 8;
    var active = false;
    var drag = null;
    var suppressClick = false;
    var suppressTimer = 0;
    var restoring = false;
    var restoreTimer = 0;
    var updateFrame = 0;
    var pos = null;
    var hasCustomPosition = false;
    var fallbackAspect = 16 / 9;
    var chromeTimer = 0;
    var pointerInside = false;
    var canHover = !!(window.matchMedia && window.matchMedia('(hover: hover) and (pointer: fine)').matches);
    var anchorLockCount = 0;
    var miniDimensions = null;
    var vhProbe = null;
    var lastInputWasKeyboard = false;
    var dismissed = false;
    var commentDock = { active: false, height: 0, left: 0, right: 0 };

    function viewportWidth() {
        return Math.max(1, document.documentElement.clientWidth || window.innerWidth || 1);
    }
    function viewportHeight() {
        return Math.max(1, document.documentElement.clientHeight || window.innerHeight || 1);
    }
    function edge() {
        return viewportWidth() <= 480 ? 8 : 16;
    }
    function currentAspect() {
        if (video.videoWidth > 0 && video.videoHeight > 0) return video.videoWidth / video.videoHeight;
        return fallbackAspect > 0 ? fallbackAspect : 16 / 9;
    }
    function miniSize() {
        var vw = viewportWidth();
        var vh = window.innerHeight || viewportHeight();
        var aspect = currentAspect();
        var maxW = Math.min(340, Math.max(200, vw * 0.30), Math.max(120, vw - 24));
        var maxH = Math.max(96, vh * 0.42);
        var width = maxW;
        var height = width / aspect;
        if (height > maxH) {
            height = maxH;
            width = height * aspect;
        }
        return { width: Math.max(120, Math.round(width)), height: Math.max(68, Math.round(height)) };
    }
    function dockBottomInset(left, width) {
        if (!commentDock.active || commentDock.height <= 0) return 0;
        if (left + width <= commentDock.left - 8 || left >= commentDock.right + 8) return 0;
        return commentDock.height + 10;
    }
    function clampPosition(left, top, width, height) {
        var margin = edge();
        var maxLeft = Math.max(margin, viewportWidth() - width - margin);
        var clampedLeft = Math.max(margin, Math.min(left, maxLeft));
        var maxTop = Math.max(margin, viewportHeight() - height - margin - dockBottomInset(clampedLeft, width));
        var minTop = Math.min(topChromeBottom() + margin, maxTop);
        return {
            left: clampedLeft,
            top: Math.max(minTop, Math.min(top, maxTop)),
        };
    }
    function setPosition(left, top) {
        playerWrap.style.setProperty('--mini-left', Math.round(left) + 'px');
        playerWrap.style.setProperty('--mini-top', Math.round(top) + 'px');
    }
    function applyMiniDimensions(size) {
        playerWrap.style.setProperty('--mini-width', size.width + 'px');
        playerWrap.style.setProperty('--mini-height', size.height + 'px');
    }
    function headerCoverTop() {
        if (!headerEl) return 0;
        var rect = headerEl.getBoundingClientRect();
        if (rect.height <= 0) return 0;
        return Math.max(0, Math.min(rect.bottom, viewportHeight()));
    }
    /* In the phone layout the watch header is static and the section nav
       sticks to the top once the video has scrolled away. The mini player
       must stay below that pinned row (and below the header on desktop) so
       the tabs and danmaku entry stay tappable. */
    function topChromeBottom() {
        var cover = headerCoverTop();
        if (!mobileNav || mobileNav.hidden) return cover;
        if (!document.body.classList.contains('watch-mobile-tabs-ready')) return cover;
        if (document.body.classList.contains('watch-mobile-comments')
            || document.body.classList.contains('watch-mobile-dm')) return cover;
        var rect = mobileNav.getBoundingClientRect();
        if (rect.height <= 0) return cover;
        if (rect.top <= cover + 2 && rect.bottom > cover) {
            cover = Math.max(cover, Math.min(rect.bottom, viewportHeight()));
        }
        return cover;
    }
    function studioOpen() {
        return !!(studio && !studio.hidden);
    }
    function blocked() {
        // In the phone tab layout the mini is only allowed in Overview.
        // Comments needs its reply forms/actions unobstructed, and Danmaku
        // pins the real player to the top instead. The tab controller emits
        // watch:tabschange when switching tabs.
        if (document.body.classList.contains('watch-mobile-dm')
            || document.body.classList.contains('watch-mobile-comments')) return true;
        if (studioOpen()) return true;
        if (document.fullscreenElement || document.webkitFullscreenElement) return true;
        if (document.pictureInPictureElement) return true;
        return false;
    }
    function css70vh() {
        if (!vhProbe) {
            vhProbe = document.createElement('div');
            vhProbe.setAttribute('aria-hidden', 'true');
            vhProbe.style.cssText = 'position:fixed;left:-9999px;top:0;width:1px;height:70vh;visibility:hidden;pointer-events:none;';
            document.body.appendChild(vhProbe);
        }
        return vhProbe.getBoundingClientRect().height;
    }
    function expectedNormalHeight() {
        var mainWidth = spacer.clientWidth;
        var aspect = currentAspect();
        if (mainWidth <= 2 || !(aspect > 0)) return 0;
        var border = 2;
        // Measure CSS 70vh with a probe instead of multiplying innerHeight:
        // mobile URL bars make JS innerHeight differ from the CSS vh used by
        // the normal video's max-height, which would otherwise mis-size the
        // placeholder for tall videos after a resize.
        var maxVideoHeight = css70vh();
        if (!(maxVideoHeight > 0)) maxVideoHeight = (window.innerHeight || viewportHeight()) * 0.7;
        var videoHeight = Math.min(Math.max(0, mainWidth - border) / aspect, maxVideoHeight);
        return Math.max(1, videoHeight + border);
    }
    function danmakuScaleFor(size) {
        if (!size || !(size.width > 0)) return 1;
        return Math.max(0.62, Math.min(1, size.width / 440));
    }
    function applyDanmakuScale() {
        if (!window.DanmakuPlayer || typeof window.DanmakuPlayer.setScale !== 'function') return;
        window.DanmakuPlayer.setScale(active && miniDimensions ? danmakuScaleFor(miniDimensions) : 1);
    }
    function prefersReducedMotion() {
        return !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
    }
    function lockScrollAnchoring() {
        var root = document.documentElement;
        anchorLockCount++;
        root.classList.add('mini-anchor-off');
        window.requestAnimationFrame(function () {
            window.requestAnimationFrame(function () {
                anchorLockCount = Math.max(0, anchorLockCount - 1);
                if (anchorLockCount === 0) root.classList.remove('mini-anchor-off');
            });
        });
    }
    function focusInMini() {
        return miniUi.contains(document.activeElement);
    }
    function keyboardFocusInMini() {
        // Mouse/touch clicks leave focus on the clicked button, but that should
        // not pin the overlay open once the pointer leaves. Only keyboard focus
        // keeps the chrome visible (and Tab navigation reveals it via keydown).
        return lastInputWasKeyboard && focusInMini();
    }
    function scheduleChromeIdle(delay) {
        if (chromeTimer) {
            window.clearTimeout(chromeTimer);
            chromeTimer = 0;
        }
        if (!active || drag || pointerInside || keyboardFocusInMini()) return;
        var wait = typeof delay === 'number' ? delay : (canHover ? 2200 : 1400);
        chromeTimer = window.setTimeout(function () {
            chromeTimer = 0;
            if (!active || drag || pointerInside || keyboardFocusInMini()) return;
            playerWrap.classList.add('mini-ui-idle');
        }, wait);
    }
    function showMiniChrome(restartTimer) {
        if (!active) return;
        playerWrap.classList.remove('mini-ui-idle');
        if (chromeTimer) {
            window.clearTimeout(chromeTimer);
            chromeTimer = 0;
        }
        if (restartTimer !== false) scheduleChromeIdle();
    }
    function syncPlayUi() {
        var playing = !video.paused && !video.ended;
        miniActions.classList.toggle('is-playing', playing);
        miniUi.classList.toggle('is-playing', playing);
        playerWrap.classList.toggle('mini-paused', !playing);
        var label = T(playing ? 'player.video_pause' : 'player.video_play');
        miniPlayBtn.setAttribute('aria-label', label);
        miniPlayBtn.title = label;
    }

    function showMini() {
        if (active || blocked()) return;
        var rect = playerWrap.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) return;
        fallbackAspect = rect.width / rect.height;
        var size = miniSize();
        var focusWasInControls = !!(lastInputWasKeyboard && document.activeElement && videoControls.contains(document.activeElement));
        dismissed = false;
        lockScrollAnchoring();

        // Claim the player's original flow space before taking it out of flow,
        // so the title, comments and side panel never jump while scrolling.
        spacer.style.height = rect.height + 'px';
        spacer.dataset.active = 'true';
        applyMiniDimensions(size);
        if (!hasCustomPosition || !pos) {
            pos = clampPosition(
                viewportWidth() - size.width - edge(),
                viewportHeight() - size.height - edge(),
                size.width,
                size.height
            );
        } else {
            pos = clampPosition(pos.left, pos.top, size.width, size.height);
        }
        setPosition(pos.left, pos.top);
        playerWrap.classList.add('player-mini');
        playerWrap.classList.add('mini-ui-idle');
        miniUi.hidden = false;
        active = true;
        miniDimensions = size;
        // Touch browsers can keep a sticky :hover on the last tapped element
        // (including the video that just became the mini). Without real hover
        // support that must not count as the pointer resting on the window.
        pointerInside = !!(canHover && playerWrap.matches && playerWrap.matches(':hover'));
        syncPlayUi();
        if (pointerInside || keyboardFocusInMini()) showMiniChrome(true);
        applyDanmakuScale();
        if (focusWasInControls) miniPlayBtn.focus({ preventScroll: true });
    }

    function releaseCapturedDrag() {
        if (drag) {
            var id = drag.id;
            drag = null;
            try {
                if (playerWrap.hasPointerCapture && playerWrap.hasPointerCapture(id)) playerWrap.releasePointerCapture(id);
            } catch (err) {}
        }
        playerWrap.classList.remove('is-dragging');
    }

    function hideMini() {
        if (!active) return;
        var focusWasInside = miniUi.contains(document.activeElement);
        active = false;
        lockScrollAnchoring();
        releaseCapturedDrag();
        window.clearTimeout(chromeTimer);
        chromeTimer = 0;
        pointerInside = false;
        window.clearTimeout(suppressTimer);
        suppressClick = false;
        playerWrap.classList.remove('player-mini');
        playerWrap.classList.remove('controls-idle');
        playerWrap.classList.remove('mini-ui-idle');
        playerWrap.classList.remove('mini-paused');
        miniUi.hidden = true;
        spacer.style.height = '';
        delete spacer.dataset.active;
        playerWrap.style.removeProperty('--mini-width');
        playerWrap.style.removeProperty('--mini-height');
        playerWrap.style.removeProperty('--mini-left');
        playerWrap.style.removeProperty('--mini-top');
        miniDimensions = null;
        applyDanmakuScale();
        if (focusWasInside) {
            var mainPlay = document.getElementById('videoPlayBtn');
            if (mainPlay) mainPlay.focus({ preventScroll: true });
        }
    }

    function restoreToPlayer() {
        if (!active) return;
        dismissed = false;
        hideMini();
        var offset;
        if (document.body.classList.contains('watch-mobile-tabs-ready')) {
            // The phone header is static and the section nav sits below the
            // video in flow, so scrolling back to the top shows the header and
            // the player together, exactly like a fresh page load.
            offset = Math.max(0, playerWrap.getBoundingClientRect().top + (window.pageYOffset || document.documentElement.scrollTop || 0));
        } else {
            var header = document.querySelector('.site-header');
            offset = (header ? header.getBoundingClientRect().height : 0) + 12;
        }
        var playerTop = playerWrap.getBoundingClientRect().top + (window.pageYOffset || document.documentElement.scrollTop || 0);
        var target = Math.max(0, playerTop - offset);
        var reduce = prefersReducedMotion();
        restoring = true;
        window.clearTimeout(restoreTimer);
        window.scrollTo({ top: target, behavior: reduce ? 'auto' : 'smooth' });
        if (reduce) {
            restoring = false;
            scheduleUpdate();
        } else {
            restoreTimer = window.setTimeout(function () {
                restoring = false;
                scheduleUpdate();
            }, 1800);
        }
        var mainPlay = document.getElementById('videoPlayBtn');
        if (mainPlay) mainPlay.focus({ preventScroll: true });
    }

    function closeMini() {
        if (!active) return;
        dismissed = true;
        try { video.pause(); } catch (err) {}
        hideMini();
        scheduleUpdate();
    }

    function handleResize() {
        if (!active) {
            scheduleUpdate();
            return;
        }
        var size = miniSize();
        applyMiniDimensions(size);
        miniDimensions = size;
        var expected = expectedNormalHeight();
        if (expected > 0 && Math.abs(spacer.getBoundingClientRect().height - expected) > 0.5) {
            lockScrollAnchoring();
            spacer.style.height = expected + 'px';
        }
        if (hasCustomPosition && pos) {
            pos = clampPosition(pos.left, pos.top, size.width, size.height);
        } else {
            pos = clampPosition(
                viewportWidth() - size.width - edge(),
                viewportHeight() - size.height - edge(),
                size.width,
                size.height
            );
        }
        setPosition(pos.left, pos.top);
        applyDanmakuScale();
        scheduleUpdate();
    }

    function update() {
        updateFrame = 0;
        var cover = topChromeBottom();
        var spacerRect = spacer.getBoundingClientRect();
        var naturalHeight = active ? spacerRect.height : playerWrap.getBoundingClientRect().height;
        var naturalBottom = spacerRect.top + naturalHeight;
        if (active) {
            if (blocked() || naturalBottom > cover + EXIT_HYSTERESIS) hideMini();
            return;
        }
        if (restoring) {
            if (naturalBottom > cover + EXIT_HYSTERESIS) {
                restoring = false;
                window.clearTimeout(restoreTimer);
            }
            return;
        }
        if (blocked()) return;
        if (naturalBottom > cover + EXIT_HYSTERESIS) dismissed = false;
        if (dismissed) return;
        if (naturalBottom <= cover) showMini();
    }

    function scheduleUpdate() {
        if (updateFrame) return;
        updateFrame = window.requestAnimationFrame(function () {
            updateFrame = 0;
            update();
        });
    }

    /* ---------------- dragging ---------------- */
    function isInteractiveTarget(target) {
        if (!(target && target.closest)) return false;
        if (target.closest('[data-mini-drag]')) return false;
        return !!target.closest('button, a, input, select, textarea, label');
    }
    function finishDrag(moved, id, options) {
        options = options || {};
        drag = null;
        playerWrap.classList.remove('is-dragging');
        if (options.releaseCapture !== false) {
            try {
                if (playerWrap.hasPointerCapture && playerWrap.hasPointerCapture(id)) playerWrap.releasePointerCapture(id);
            } catch (err) {}
        }
        if (moved) {
            hasCustomPosition = true;
            scheduleUpdate();
        }
        if (moved && options.suppressClick) {
            window.clearTimeout(suppressTimer);
            suppressTimer = window.setTimeout(function () { suppressClick = false; }, 140);
        } else {
            suppressClick = false;
        }
    }
    playerWrap.addEventListener('pointerdown', function (event) {
        if (!active) {
            suppressClick = false;
            return;
        }
        if (event.isPrimary === false) return;
        if (event.pointerType === 'mouse' && event.button !== 0) return;
        if (drag) return;
        suppressClick = false;
        if (event.pointerType === 'touch') {
            canHover = false;
            pointerInside = false;
        } else if (event.pointerType === 'mouse') {
            canHover = true;
        }
        if (isInteractiveTarget(event.target)) return;
        var rect = playerWrap.getBoundingClientRect();
        drag = {
            id: event.pointerId,
            startX: event.clientX,
            startY: event.clientY,
            left: rect.left,
            top: rect.top,
            width: rect.width,
            height: rect.height,
            moved: false,
        };
    });
    window.addEventListener('pointermove', function (event) {
        if (!drag || event.pointerId !== drag.id) return;
        if (event.pointerType === 'mouse' && event.buttons === 0) {
            finishDrag(drag.moved, drag.id, { suppressClick: false });
            return;
        }
        var dx = event.clientX - drag.startX;
        var dy = event.clientY - drag.startY;
        if (!drag.moved) {
            if (dx * dx + dy * dy < DRAG_THRESHOLD * DRAG_THRESHOLD) return;
            drag.moved = true;
            suppressClick = true;
            playerWrap.classList.add('is-dragging');
            if (canHover) showMiniChrome(true);
            try { playerWrap.setPointerCapture(drag.id); } catch (err) {}
        }
        if (event.cancelable) event.preventDefault();
        var next = clampPosition(drag.left + dx, drag.top + dy, drag.width, drag.height);
        pos = next;
        setPosition(next.left, next.top);
    }, { passive: false });
    function onPointerUp(event) {
        if (!drag || (event && event.pointerId !== drag.id)) return;
        finishDrag(drag.moved, drag.id, { suppressClick: true });
    }
    function onPointerCancel(event) {
        if (!drag || (event && event.pointerId !== drag.id)) return;
        finishDrag(drag.moved, drag.id, { suppressClick: false });
    }
    window.addEventListener('pointerup', onPointerUp);
    window.addEventListener('pointercancel', onPointerCancel);
    playerWrap.addEventListener('lostpointercapture', function (event) {
        // Touch pointers start with implicit capture on the video; moving
        // capture to the player wrap bubbles the video's release here. Only
        // a loss on the wrap itself should cancel the drag.
        if (!drag || event.target !== playerWrap) return;
        finishDrag(drag.moved, drag.id, { releaseCapture: false, suppressClick: false });
    });
    window.addEventListener('blur', function () {
        if (!drag) return;
        finishDrag(drag.moved, drag.id, { suppressClick: false });
    });
    playerWrap.addEventListener('click', function (event) {
        if (!suppressClick) return;
        suppressClick = false;
        event.preventDefault();
        event.stopPropagation();
    }, true);
    playerWrap.addEventListener('dragstart', function (event) {
        if (active) event.preventDefault();
    });
    playerWrap.addEventListener('pointerenter', function (event) {
        if (!active) return;
        if (event.pointerType === 'touch') {
            canHover = false;
            pointerInside = false;
            return;
        }
        if (event.pointerType === 'mouse') canHover = true;
        pointerInside = true;
        showMiniChrome(true);
    });
    playerWrap.addEventListener('pointermove', function (event) {
        if (!active) return;
        if (event.pointerType === 'touch') {
            canHover = false;
            pointerInside = false;
            return;
        }
        if (event.pointerType === 'mouse') canHover = true;
        pointerInside = true;
        showMiniChrome(true);
    });
    playerWrap.addEventListener('pointerleave', function () {
        if (!active) return;
        pointerInside = false;
        if (!canHover) return;
        scheduleChromeIdle(600);
    });
    miniUi.addEventListener('focusin', function () {
        if (active && lastInputWasKeyboard) showMiniChrome(true);
    });
    miniUi.addEventListener('focusout', function () {
        window.setTimeout(function () {
            if (!active || keyboardFocusInMini()) return;
            if (pointerInside) return;
            playerWrap.classList.add('mini-ui-idle');
        }, 0);
    });

    /* ---------------- mini controls ---------------- */
    miniPlayBtn.addEventListener('click', function () {
        if (video.paused || video.ended) {
            var promise = video.play();
            if (promise && promise.catch) promise.catch(function () {});
        } else {
            video.pause();
        }
    });
    miniRestoreBtn.addEventListener('click', restoreToPlayer);
    miniCloseBtn.addEventListener('click', closeMini);
    video.addEventListener('play', syncPlayUi);
    video.addEventListener('pause', syncPlayUi);
    video.addEventListener('ended', syncPlayUi);
    video.addEventListener('loadedmetadata', function () {
        if (active) handleResize();
        else scheduleUpdate();
    });
    video.addEventListener('enterpictureinpicture', scheduleUpdate);
    video.addEventListener('leavepictureinpicture', scheduleUpdate);
    document.addEventListener('fullscreenchange', scheduleUpdate);
    document.addEventListener('webkitfullscreenchange', scheduleUpdate);
    document.addEventListener('visibilitychange', function () {
        if (!document.hidden) scheduleUpdate();
    });
    if (studio && typeof MutationObserver !== 'undefined') {
        new MutationObserver(scheduleUpdate).observe(studio, { attributes: true, attributeFilter: ['hidden'] });
    }
    if (headerEl && typeof ResizeObserver !== 'undefined') {
        // Login/logout swaps the header in place (taller guest vs signed-in
        // mobile header); eligibility and the drag top clamp depend on it.
        new ResizeObserver(function () {
            if (active) handleResize();
            else scheduleUpdate();
        }).observe(headerEl);
    }
    document.addEventListener('auth:login', scheduleUpdate);
    document.addEventListener('watch:tabschange', scheduleUpdate);
    document.addEventListener('video:stagechange', function () {
        // Seamless quality handover: the new <video> is already playing (or
        // paused) at the same timestamp; refresh the mini chrome and sizing.
        syncPlayUi();
        if (active) handleResize();
        else scheduleUpdate();
    });
    window.addEventListener('comments:dock', function (event) {
        var detail = event.detail || {};
        commentDock.active = !!detail.active;
        commentDock.height = Number(detail.height) || 0;
        commentDock.left = Number(detail.left) || 0;
        commentDock.right = Number(detail.right) || 0;
        if (active) handleResize();
        else scheduleUpdate();
    });
    window.addEventListener('scroll', scheduleUpdate, { passive: true });
    window.addEventListener('resize', handleResize);
    window.addEventListener('pageshow', scheduleUpdate);
    window.addEventListener('orientationchange', handleResize);
    window.addEventListener('keydown', function () { lastInputWasKeyboard = true; }, true);
    window.addEventListener('pointerdown', function () { lastInputWasKeyboard = false; }, true);
    window.addEventListener('wheel', function () { lastInputWasKeyboard = false; }, { capture: true, passive: true });

    window.VideoMiniPlayer = {
        isActive: function () { return active; },
        restore: restoreToPlayer,
        close: closeMini,
        refresh: scheduleUpdate,
    };

    syncPlayUi();
    scheduleUpdate();
})();
