/* Mobile watch page (<=760px): Bilibili-style sections + player-first layout.

   Video is full-bleed at the top, followed by a compact nav row:
     简介  |  评论  |  高级        [点我发弹幕]  [danmaku on/off]
   - 简介 owns the uploader/title/actions/description/AI Q&A/up-next.
   - 评论 pins the real player at the top (continues playing); when the video is
     paused/ended the video collapses to a compact "继续播放" bar.
   - 高级 owns the danmaku list + advanced studio (the real player is pinned).
   - Tapping "点我发弹幕" opens the normal composer as a bottom sheet from any
     tab; the composer is the same .danmaku-bar used on desktop.
   - A floating mini player is used only in 简介 (the other tabs pin the video
     themselves), so it can never cover comments or the editor.

   Desktop (>760px) markup and behaviour are unchanged; growing the viewport
   restores every moved node and attribute.

   Stable integration surface for future apps:
     window.WatchMobileTabs.activate('overview' | 'comments' | 'danmaku', {scroll, focus})
     window.WatchMobileTabs.reveal() / refresh() / getActive() / isMobile()
     window.WatchMobileTabs.openComposer() / closeComposer() / isComposerOpen()
     document events: watch:tabschange {tab, previous, mobile, source}
                      watch:composerchange {open}
   Body classes: watch-mobile-tabs-ready, watch-mobile-comments,
                 watch-mobile-comments-paused, watch-mobile-dm,
                 watch-mobile-dm-editing, dm-composer-open
   Body attribute: data-watch-tab="overview|comments|danmaku" (mobile only)
   CSS variables: --watch-mobile-header-h, --watch-player-h,
                  --watch-mobile-tabs-h, --watch-mobile-resume-h
*/
(function initWatchMobileTabs() {
    'use strict';

    var tabsEl = document.getElementById('watchMobileTabs');
    if (!tabsEl) return;
    var navEl = document.getElementById('watchMobileNav');
    var dmEntry = document.getElementById('watchMobileDmEntry');
    var dmTools = document.getElementById('watchMobileDmTools');
    var toggleBtn = document.getElementById('danmakuToggle');

    var overviewPanel = document.getElementById('watchMobileOverviewPanel');
    var commentsSection = document.getElementById('commentsSection');
    var dmPanel = document.getElementById('watchMobileDmPanel');
    var relatedSlot = document.getElementById('watchMobileRelatedSlot');
    var overviewEmpty = document.getElementById('watchMobileOverviewEmpty');
    var uploaderRow = document.querySelector('.watch-main .uploader-row');
    var related = document.getElementById('relatedVideos');
    var aside = document.querySelector('.watch-side');
    var side = document.getElementById('danmakuSide');
    var bar = document.querySelector('.danmaku-bar');
    var studio = document.getElementById('danmakuStudio');
    var header = document.querySelector('.site-header');
    var playerWrap = document.querySelector('.player-wrap');
    var spacer = document.getElementById('playerMiniSpacer');
    var summaryPanel = document.getElementById('summaryPanel');
    var askPanel = document.getElementById('askPanel');
    var titleEl = document.querySelector('.watch-main > .watch-title');
    var engagement = document.querySelector('.watch-main > .watch-engagement');
    var reactionGroup = document.querySelector('.watch-main .reaction-group');
    var ratingPill = document.querySelector('.watch-main .rating-pill');
    var viewStats = document.querySelector('.watch-main .watch-view-stats');
    var resumeBar = document.getElementById('watchMobileResumeBar');
    var resumeLabel = document.getElementById('watchMobileResumeLabel');
    var resumeTime = document.getElementById('watchMobileResumeTime');
    var composerSheet = document.getElementById('dmComposerSheet');
    var composerBackdrop = document.getElementById('dmComposerBackdrop');
    var composerBody = document.getElementById('dmComposerBody');
    var composerClose = document.getElementById('dmComposerClose');
    var dmInput = document.getElementById('danmakuInput');
    var dmSettingsPanel = document.getElementById('danmakuSettings');
    var dmColorPicker = document.getElementById('dmColorPicker');
    var video = window.VideoStage && window.VideoStage.video
        ? window.VideoStage.video
        : document.getElementById('video');
    var tabButtons = Array.prototype.slice.call(tabsEl.querySelectorAll('[data-watch-tab]'));
    var body = document.body;
    var root = document.documentElement;
    var mq = window.matchMedia ? window.matchMedia('(max-width: 760px)') : null;
    var BREAKPOINT = 760;
    var TAB_NAMES = ['overview', 'comments', 'danmaku'];
    var RESUME_FALLBACK_HEIGHT = 44;
    var active = 'overview';
    var mobileApplied = false;
    var composerOpen = false;
    var revealFrame = 0;
    var stuckFrame = 0;
    var metricFrame = 0;
    var metricsObserved = false;
    var lastPlayerHeight = 0;

    /* Capture the desktop layout before anything is moved, so growing the
       viewport restores the exact original nodes and positions. */
    function snapshot(node) {
        if (!node) return null;
        return { node: node, parent: node.parentNode, next: node.nextSibling };
    }
    var origin = {
        bar: snapshot(bar),
        side: snapshot(side),
        related: snapshot(related),
        toggle: snapshot(toggleBtn),
        uploader: snapshot(uploaderRow),
        rating: snapshot(ratingPill),
        asideHidden: aside ? aside.hidden : false,
        overviewHidden: overviewPanel ? overviewPanel.hidden : false,
        commentsHidden: commentsSection ? commentsSection.hidden : false,
        uploaderHidden: uploaderRow ? uploaderRow.hidden : false,
        overviewRole: overviewPanel ? overviewPanel.getAttribute('role') : null,
        overviewLabelledBy: overviewPanel ? overviewPanel.getAttribute('aria-labelledby') : null,
        commentsRole: commentsSection ? commentsSection.getAttribute('role') : null,
        commentsLabelledBy: commentsSection ? commentsSection.getAttribute('aria-labelledby') : null,
    };

    function isMobile() {
        return mq ? mq.matches : (window.innerWidth || root.clientWidth || 0) <= BREAKPOINT;
    }

    function scrollY() {
        return window.pageYOffset || root.scrollTop || 0;
    }

    function prefersReducedMotion() {
        return !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
    }

    function measureHeaderHeight() {
        return header ? header.offsetHeight : 0;
    }

    function measureNavHeight() {
        return navEl && !navEl.hidden ? navEl.offsetHeight : 0;
    }

    function measureResumeHeight() {
        if (!resumeBar) return 0;
        return resumeBar.offsetHeight || RESUME_FALLBACK_HEIGHT;
    }

    /* While the mini player is active the real player element is fixed in the
       corner, but the spacer keeps its natural slot height. When comments pause
       the video it is display:none, so keep the last natural height for CSS
       offsets and restore it on resume. */
    function measurePlayerHeight() {
        var h = 0;
        if (spacer && spacer.dataset && spacer.dataset.active === 'true' && spacer.offsetHeight > 0) {
            h = spacer.offsetHeight;
        } else if (playerWrap) {
            h = playerWrap.offsetHeight;
        }
        if (h > 0) lastPlayerHeight = h;
        return h || lastPlayerHeight;
    }

    function setMetric(name, value) {
        root.style.setProperty(name, value.toFixed(2) + 'px');
    }

    function updateMetrics() {
        metricFrame = 0;
        if (!mobileApplied) return;
        setMetric('--watch-mobile-header-h', measureHeaderHeight());
        setMetric('--watch-player-h', measurePlayerHeight());
        setMetric('--watch-mobile-tabs-h', measureNavHeight());
        setMetric('--watch-mobile-resume-h', measureResumeHeight());
    }

    function scheduleMetrics() {
        if (metricFrame) return;
        metricFrame = window.requestAnimationFrame(updateMetrics);
    }

    function isVideoPaused() {
        return !video || !!video.paused || !!video.ended;
    }

    /* A finished video reopened from saved progress sits at 0:00, paused and
       not technically `ended`. The progress controller still marks it as
       `data-progress-state="finished"`; the resume bar should offer 重新播放
       in that case, matching the player's own overlay. */
    function isFinishedProgress() {
        if (video && video.ended) return true;
        return !!(playerWrap && playerWrap.dataset && playerWrap.dataset.progressState === 'finished');
    }

    function formatClock(seconds) {
        var total = Number(seconds);
        if (!isFinite(total) || total < 0) total = 0;
        total = Math.floor(total);
        var h = Math.floor(total / 3600);
        var m = Math.floor((total % 3600) / 60);
        var s = total % 60;
        var pad = function (n) { return n < 10 ? '0' + n : String(n); };
        return h > 0 ? h + ':' + pad(m) + ':' + pad(s) : m + ':' + pad(s);
    }

    function updateResumeBar() {
        if (!resumeBar) return;
        var ended = isFinishedProgress();
        var label = resumeBar.getAttribute('data-label-continue') || '';
        if (ended) label = resumeBar.getAttribute('data-label-replay') || label;
        if (resumeLabel) resumeLabel.textContent = label;
        var timeText = '';
        if (video) {
            var current = Number(video.currentTime) || 0;
            var duration = Number(video.duration);
            timeText = formatClock(current) + (isFinite(duration) && duration > 0 ? ' / ' + formatClock(duration) : '');
        }
        if (resumeTime) resumeTime.textContent = timeText;
        resumeBar.setAttribute('aria-label', (label + (timeText ? ' ' + timeText : '')).trim());
    }

    function syncVideoState() {
        var paused = isVideoPaused();
        var comments = mobileApplied && active === 'comments';
        var showBar = comments && paused;
        body.classList.toggle('watch-mobile-comments-paused', showBar);
        if (resumeBar) resumeBar.hidden = !showBar;
        updateResumeBar();
        if (mobileApplied) {
            updateMetrics();
            scheduleStuck();
        }
    }

    function syncStuck() {
        stuckFrame = 0;
        if (!mobileApplied || !navEl) return;
        var stickyTop = 0;
        if (active === 'comments') {
            stickyTop = body.classList.contains('watch-mobile-comments-paused')
                ? measureResumeHeight()
                : measurePlayerHeight();
        } else if (active === 'danmaku') {
            stickyTop = measurePlayerHeight();
        }
        var rect = navEl.getBoundingClientRect();
        var stuck = scrollY() > 0 && rect.top <= stickyTop + 0.75;
        navEl.classList.toggle('is-stuck', stuck);
    }

    function scheduleStuck() {
        if (stuckFrame) return;
        stuckFrame = window.requestAnimationFrame(syncStuck);
    }

    function hasExtraOverviewContent() {
        return !!(summaryPanel || askPanel || related);
    }

    function updateTabUi() {
        tabButtons.forEach(function (btn) {
            var on = btn.getAttribute('data-watch-tab') === active;
            btn.classList.toggle('active', on);
            btn.setAttribute('aria-selected', on ? 'true' : 'false');
            btn.tabIndex = on ? 0 : -1;
        });
        tabsEl.setAttribute('data-active-tab', active);
        if (navEl) navEl.setAttribute('data-active-tab', active);
        body.setAttribute('data-watch-tab', active);
        body.classList.toggle('watch-mobile-dm', mobileApplied && active === 'danmaku');
        body.classList.toggle('watch-mobile-comments', mobileApplied && active === 'comments');
    }

    function syncEditingClass() {
        var editing = !!mobileApplied && active === 'danmaku' && !!studio && !studio.hidden;
        body.classList.toggle('watch-mobile-dm-editing', editing);
    }

    function applyTabState() {
        if (!mobileApplied) return;
        var overview = active === 'overview';
        if (overviewPanel) overviewPanel.hidden = !overview;
        if (commentsSection) commentsSection.hidden = active !== 'comments';
        if (dmPanel) dmPanel.hidden = active !== 'danmaku';
        if (uploaderRow) uploaderRow.hidden = !overview;
        if (relatedSlot) relatedSlot.hidden = !(overview && related);
        if (overviewEmpty) overviewEmpty.hidden = !(overview && !hasExtraOverviewContent());
    }

    function firstOverviewTarget() {
        if (uploaderRow && !uploaderRow.hidden) return uploaderRow;
        if (titleEl) return titleEl;
        if (summaryPanel) return summaryPanel;
        if (askPanel) return askPanel;
        if (relatedSlot && !relatedSlot.hidden) return relatedSlot;
        if (overviewEmpty && !overviewEmpty.hidden) return overviewEmpty;
        return overviewPanel || navEl || tabsEl;
    }

    function revealTarget() {
        if (active === 'comments') return commentsSection;
        if (active === 'danmaku') {
            /* While editing, bring the studio (with its inner list/studio
               switch) directly under the pinned video + nav instead of the
               list above it. */
            if (studio && !studio.hidden && side) return side;
            return dmPanel;
        }
        return firstOverviewTarget();
    }

    /* Scroll the active section just below the sticky chrome. Runs on the next
       frame: switching tabs may retract the mini player or swap the pinned
       video for the resume bar, and the natural heights must be measured first. */
    function revealNow() {
        revealFrame = 0;
        if (!mobileApplied || !isMobile()) return;
        updateMetrics();
        var target = revealTarget();
        if (!target || target.hidden) return;
        var navH = measureNavHeight();
        var stickyH = navH;
        if (active === 'comments') {
            stickyH += body.classList.contains('watch-mobile-comments-paused')
                ? measureResumeHeight()
                : measurePlayerHeight();
        } else if (active === 'danmaku') {
            stickyH += measurePlayerHeight();
        }
        var rect = target.getBoundingClientRect();
        var top = Math.max(0, rect.top + scrollY() - stickyH - 8);
        /* When the editor opens, make sure the text field itself is visible
           above the sticky preview/send footer. On short phones (320x568) this
           scrolls the studio slightly further; on 375x667 it is a few pixels. */
        if (active === 'danmaku' && studio && !studio.hidden) {
            var textField = document.getElementById('dmTextInput');
            var footer = document.querySelector('.dm-studio-footer');
            if (textField && textField.getClientRects().length && footer) {
                var fieldBottom = textField.getBoundingClientRect().bottom + scrollY();
                var visibleBottom = window.innerHeight - footer.offsetHeight - 4;
                if (visibleBottom > 160) top = Math.max(top, fieldBottom - visibleBottom);
            }
        }
        try {
            window.scrollTo({ top: top, behavior: prefersReducedMotion() ? 'auto' : 'smooth' });
        } catch (err) {
            window.scrollTo(0, top);
        }
        scheduleStuck();
    }

    function reveal() {
        if (!mobileApplied || !isMobile()) return;
        if (revealFrame) window.cancelAnimationFrame(revealFrame);
        revealFrame = window.requestAnimationFrame(revealNow);
    }

    function dispatchChange(previous, source) {
        var detail = {
            tab: active,
            previous: previous,
            mobile: mobileApplied,
            source: source || 'api',
        };
        try {
            document.dispatchEvent(new CustomEvent('watch:tabschange', { detail: detail, bubbles: true }));
        } catch (err) { /* very old browsers: integration is optional */ }
    }

    function dispatchComposer(open) {
        try {
            document.dispatchEvent(new CustomEvent('watch:composerchange', { detail: { open: !!open }, bubbles: true }));
        } catch (err) {}
    }

    function focusTab(name) {
        var btn = tabButtons.filter(function (b) { return b.getAttribute('data-watch-tab') === name; })[0];
        if (btn) {
            try { btn.focus({ preventScroll: true }); } catch (err) { btn.focus(); }
        }
    }

    /* ---------------- normal danmaku bottom composer ---------------- */

    function syncComposerViewport() {
        if (!composerOpen || !composerSheet) return;
        var vv = window.visualViewport;
        if (!vv) {
            composerSheet.style.removeProperty('--dm-keyboard-inset');
            return;
        }
        var inset = Math.max(0, (window.innerHeight || 0) - vv.height - vv.offsetTop);
        composerSheet.style.setProperty('--dm-keyboard-inset', Math.round(inset) + 'px');
    }

    function composerFocusables() {
        if (!composerSheet) return [];
        var selector = 'button, input, select, textarea, a[href], [tabindex]';
        return Array.prototype.slice.call(composerSheet.querySelectorAll(selector)).filter(function (el) {
            if (el.disabled || el.hidden) return false;
            if (el.tabIndex < 0) return false;
            if (el.getAttribute('aria-hidden') === 'true') return false;
            return el.getClientRects().length > 0;
        });
    }

    function openComposer() {
        if (!mobileApplied || !composerSheet) return false;
        if (composerOpen) {
            if (dmInput) {
                try { dmInput.focus({ preventScroll: true }); } catch (err) {}
            }
            return true;
        }
        composerOpen = true;
        composerSheet.hidden = false;
        if (composerBackdrop) composerBackdrop.hidden = false;
        composerSheet.style.removeProperty('--dm-keyboard-inset');
        body.classList.add('dm-composer-open');
        if (dmEntry) dmEntry.setAttribute('aria-expanded', 'true');
        dispatchComposer(true);
        window.requestAnimationFrame(function () {
            if (!composerOpen) return;
            syncComposerViewport();
            var target = dmInput || composerSheet;
            if (target) {
                try { target.focus({ preventScroll: true }); } catch (err) {}
            }
        });
        return true;
    }

    function closeComposer(restoreFocus) {
        if (!composerOpen || !composerSheet) return;
        composerOpen = false;
        composerSheet.hidden = true;
        if (composerBackdrop) composerBackdrop.hidden = true;
        composerSheet.style.removeProperty('--dm-keyboard-inset');
        body.classList.remove('dm-composer-open');
        if (dmEntry) dmEntry.setAttribute('aria-expanded', 'false');
        dispatchComposer(false);
        if (restoreFocus && dmEntry) {
            try { dmEntry.focus({ preventScroll: true }); } catch (err) {}
        }
    }

    function setActive(name, options) {
        options = options || {};
        if (composerOpen) closeComposer(false);
        var previous = options.initial ? null : active;
        var changed = previous !== name;
        active = name;

        updateTabUi();
        applyTabState();
        syncVideoState();
        syncEditingClass();
        updateMetrics();

        /* Notify listeners before the studio auto-opens, so the mini player
           reacts to the new tab (and hides itself) before we measure/scroll. */
        if (changed || options.initial) dispatchChange(previous, options.source || 'api');

        var autoOpened = false;
        if (name === 'danmaku' && window.CURRENT_USER && studio && studio.hidden) {
            var advancedTab = document.getElementById('dmSideTabAdvanced');
            if (advancedTab) {
                advancedTab.click();
                autoOpened = !studio.hidden;
            }
        } else if (name !== 'danmaku' && previous === 'danmaku' && studio && !studio.hidden) {
            var listTab = document.getElementById('dmSideTabList');
            if (listTab) listTab.click();
        }
        syncEditingClass();
        syncVideoState();
        updateMetrics();

        if (options.focus) focusTab(active);

        if (options.scroll !== false) {
            /* enterAdvanced() asks us to reveal the panel when it opens the
               studio, so avoid scheduling a second scroll in that case. */
            if (!autoOpened) reveal();
        } else {
            scheduleStuck();
        }
    }

    function restoreNode(info) {
        if (!info || !info.node || !info.parent) return;
        var before = info.next && info.next.parentNode === info.parent ? info.next : null;
        info.parent.insertBefore(info.node, before);
    }

    function setupMobile() {
        if (mobileApplied) return;
        mobileApplied = true;

        /* Composer goes into the bottom sheet; its on/off button becomes a
           compact icon in the nav row. The uploader moves above the title and
           the rating pill joins the stats line, mirroring the Bilibili layout. */
        if (bar && composerBody) composerBody.appendChild(bar);
        if (toggleBtn && dmTools) dmTools.appendChild(toggleBtn);
        if (uploaderRow && titleEl && titleEl.parentNode) titleEl.parentNode.insertBefore(uploaderRow, titleEl);
        if (ratingPill && viewStats) viewStats.appendChild(ratingPill);
        if (side && dmPanel) dmPanel.appendChild(side);
        if (related && relatedSlot) relatedSlot.appendChild(related);
        if (aside) aside.hidden = true;

        if (overviewPanel) {
            overviewPanel.setAttribute('role', 'tabpanel');
            overviewPanel.setAttribute('aria-labelledby', 'watchTabOverview');
        }
        if (commentsSection) {
            commentsSection.setAttribute('role', 'tabpanel');
            commentsSection.setAttribute('aria-labelledby', 'watchTabComments');
        }

        if (navEl) navEl.hidden = false;
        tabsEl.hidden = false;
        body.classList.add('watch-mobile-tabs-ready');
        applyTabState();
        syncVideoState();
        syncEditingClass();
        updateMetrics();
        observeMetrics();
        scheduleMetrics();
        scheduleStuck();
    }

    function revertDesktop() {
        if (!mobileApplied) return;
        if (composerOpen) closeComposer(false);
        mobileApplied = false;
        if (revealFrame) { window.cancelAnimationFrame(revealFrame); revealFrame = 0; }

        /* Restore the moved nodes. Related before the side (its original next
           sibling may be the recommendations), bar before the toggle. */
        restoreNode(origin.rating);
        restoreNode(origin.uploader);
        restoreNode(origin.related);
        restoreNode(origin.side);
        restoreNode(origin.bar);
        restoreNode(origin.toggle);

        if (uploaderRow) uploaderRow.hidden = origin.uploaderHidden;
        if (overviewPanel) {
            overviewPanel.hidden = origin.overviewHidden;
            if (origin.overviewRole == null) overviewPanel.removeAttribute('role');
            else overviewPanel.setAttribute('role', origin.overviewRole);
            if (origin.overviewLabelledBy == null) overviewPanel.removeAttribute('aria-labelledby');
            else overviewPanel.setAttribute('aria-labelledby', origin.overviewLabelledBy);
        }
        if (commentsSection) {
            commentsSection.hidden = origin.commentsHidden;
            if (origin.commentsRole == null) commentsSection.removeAttribute('role');
            else commentsSection.setAttribute('role', origin.commentsRole);
            if (origin.commentsLabelledBy == null) commentsSection.removeAttribute('aria-labelledby');
            else commentsSection.setAttribute('aria-labelledby', origin.commentsLabelledBy);
        }
        if (relatedSlot) relatedSlot.hidden = true;
        if (overviewEmpty) overviewEmpty.hidden = true;
        if (dmPanel) dmPanel.hidden = true;
        if (aside) aside.hidden = origin.asideHidden;
        if (resumeBar) resumeBar.hidden = true;

        if (navEl) {
            navEl.hidden = true;
            navEl.classList.remove('is-stuck');
            navEl.removeAttribute('data-active-tab');
        }
        tabsEl.hidden = true;
        tabsEl.removeAttribute('data-active-tab');
        body.classList.remove(
            'watch-mobile-tabs-ready', 'watch-mobile-comments', 'watch-mobile-comments-paused',
            'watch-mobile-dm', 'watch-mobile-dm-editing', 'dm-composer-open'
        );
        body.removeAttribute('data-watch-tab');

        root.style.removeProperty('--watch-mobile-header-h');
        root.style.removeProperty('--watch-player-h');
        root.style.removeProperty('--watch-mobile-tabs-h');
        root.style.removeProperty('--watch-mobile-resume-h');
    }

    function activate(name, options) {
        if (TAB_NAMES.indexOf(name) < 0) name = 'overview';
        options = options || {};
        if (!isMobile()) {
            active = name;
            return false;
        }
        if (!mobileApplied) setupMobile();
        setActive(name, options);
        return true;
    }

    function handleViewport() {
        if (isMobile()) {
            if (!mobileApplied) {
                setupMobile();
                setActive(active, { scroll: false, initial: true, source: 'layout' });
            } else {
                scheduleMetrics();
                scheduleStuck();
            }
        } else if (mobileApplied) {
            revertDesktop();
            dispatchChange(active, 'layout');
        }
    }

    var api = {
        version: 2,
        breakpoint: BREAKPOINT,
        tabs: TAB_NAMES.slice(),
        isMobile: function () { return mobileApplied && isMobile(); },
        getActive: function () { return active; },
        activate: activate,
        reveal: reveal,
        openComposer: openComposer,
        closeComposer: function () { closeComposer(false); },
        isComposerOpen: function () { return composerOpen; },
        refresh: function () {
            if (mobileApplied) {
                updateMetrics();
                scheduleStuck();
            }
        },
    };
    window.WatchMobileTabs = api;

    tabButtons.forEach(function (btn) {
        btn.addEventListener('click', function () {
            activate(btn.getAttribute('data-watch-tab'), { scroll: true, source: 'user' });
        });
    });

    tabsEl.addEventListener('keydown', function (event) {
        if (tabButtons.indexOf(event.target) < 0) return;
        var index = TAB_NAMES.indexOf(active);
        var next = -1;
        if (event.key === 'ArrowRight') next = (index + 1) % TAB_NAMES.length;
        else if (event.key === 'ArrowLeft') next = (index + TAB_NAMES.length - 1) % TAB_NAMES.length;
        else if (event.key === 'Home') next = 0;
        else if (event.key === 'End') next = TAB_NAMES.length - 1;
        if (next < 0) return;
        event.preventDefault();
        activate(TAB_NAMES[next], { scroll: true, focus: true, source: 'keyboard' });
    });

    if (dmEntry) {
        dmEntry.addEventListener('click', function () { openComposer(); });
    }
    /* A successful send from the bottom composer returns to the page, like
       Bilibili's composer. Desktop ignores this event. */
    document.addEventListener('danmaku:sent', function () {
        if (composerOpen) closeComposer(true);
    });
    if (composerClose) composerClose.addEventListener('click', function () { closeComposer(true); });
    if (composerBackdrop) composerBackdrop.addEventListener('click', function () { closeComposer(true); });
    if (composerSheet) {
        composerSheet.addEventListener('keydown', function (event) {
            if (event.key !== 'Tab' || !composerOpen) return;
            var items = composerFocusables();
            if (!items.length) return;
            var first = items[0];
            var last = items[items.length - 1];
            var current = document.activeElement;
            if (event.shiftKey) {
                if (current === first || !composerSheet.contains(current)) {
                    event.preventDefault();
                    last.focus();
                }
            } else if (current === last) {
                event.preventDefault();
                first.focus();
            }
        });
    }
    document.addEventListener('keydown', function (event) {
        if (event.key !== 'Escape' || !composerOpen || event.defaultPrevented) return;
        /* Let an open settings/colour sheet consume the first Escape. */
        if (dmSettingsPanel && !dmSettingsPanel.hidden) return;
        if (dmColorPicker && !dmColorPicker.hidden) return;
        event.preventDefault();
        closeComposer(true);
    });

    if (resumeBar) {
        resumeBar.addEventListener('click', function () {
            if (!video) return;
            try {
                if (isFinishedProgress() || (isFinite(video.duration) && video.duration > 0 && video.currentTime >= video.duration - 0.05)) {
                    video.currentTime = 0;
                }
            } catch (err) {}
            try {
                var played = video.play();
                if (played && played.catch) played.catch(function () {});
            } catch (err) {}
        });
    }

    if (video) {
        ['play', 'pause', 'ended', 'loadedmetadata', 'durationchange'].forEach(function (type) {
            video.addEventListener(type, syncVideoState);
        });
        video.addEventListener('timeupdate', function () {
            if (body.classList.contains('watch-mobile-comments-paused')) updateResumeBar();
        });
    }
    document.addEventListener('video:stagechange', function () {
        syncVideoState();
        scheduleMetrics();
        scheduleStuck();
    });

    if (studio && typeof MutationObserver !== 'undefined') {
        var studioWasOpen = !studio.hidden;
        new MutationObserver(function () {
            var open = !studio.hidden;
            syncEditingClass();
            /* Closing the studio (list tab, Esc, after sending) brings the
               danmaku list/panel back under the pinned video. */
            if (studioWasOpen && !open && mobileApplied && active === 'danmaku') reveal();
            studioWasOpen = open;
        }).observe(studio, { attributes: true, attributeFilter: ['hidden'] });
    }

    function observeMetrics() {
        if (metricsObserved || typeof ResizeObserver === 'undefined') return;
        metricsObserved = true;
        var observer = new ResizeObserver(function () {
            if (!mobileApplied) return;
            scheduleMetrics();
            scheduleStuck();
        });
        if (header) observer.observe(header);
        if (playerWrap) observer.observe(playerWrap);
        if (spacer) observer.observe(spacer);
        if (navEl) observer.observe(navEl);
        if (resumeBar) observer.observe(resumeBar);
    }

    if (window.visualViewport) {
        window.visualViewport.addEventListener('resize', syncComposerViewport);
        window.visualViewport.addEventListener('scroll', syncComposerViewport);
    }

    window.addEventListener('scroll', scheduleStuck, { passive: true });
    window.addEventListener('resize', function () {
        handleViewport();
        scheduleMetrics();
        scheduleStuck();
        syncComposerViewport();
    });
    window.addEventListener('orientationchange', function () {
        scheduleMetrics();
        scheduleStuck();
        reveal();
        syncComposerViewport();
    });
    if (mq) {
        if (mq.addEventListener) mq.addEventListener('change', handleViewport);
        else if (mq.addListener) mq.addListener(handleViewport);
    }

    handleViewport();
})();
