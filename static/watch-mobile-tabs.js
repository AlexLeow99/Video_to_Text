/* Mobile watch page sections (<=760px): Overview (description + up next),
   Comments and Advanced danmaku.

   Below the breakpoint this controller turns the long single column into three
   accessible tabs, moves the danmaku composer/list/studio into the Danmaku
   section, pins the video while the Danmaku section owns the viewport (so the
   editing stage stays visible), and restores the original desktop DOM when the
   viewport grows again. Desktop markup and behaviour are left untouched.

   Stable integration surface for future apps:
     window.WatchMobileTabs.activate('overview' | 'comments' | 'danmaku', {scroll, focus})
     window.WatchMobileTabs.reveal()
     window.WatchMobileTabs.getActive()
     window.WatchMobileTabs.isMobile()
     window.WatchMobileTabs.refresh()
     document event: watch:tabschange  { tab, previous, mobile, source }
   Body classes: watch-mobile-tabs-ready, watch-mobile-comments, watch-mobile-dm,
                 watch-mobile-dm-editing
   Body attribute: data-watch-tab="overview|comments|danmaku" (mobile only)
   CSS variables: --watch-mobile-header-h, --watch-player-h, --watch-mobile-tabs-h
*/
(function initWatchMobileTabs() {
    'use strict';

    var tabsEl = document.getElementById('watchMobileTabs');
    if (!tabsEl) return;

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
    var tabButtons = Array.prototype.slice.call(tabsEl.querySelectorAll('[data-watch-tab]'));
    var body = document.body;
    var root = document.documentElement;
    var mq = window.matchMedia ? window.matchMedia('(max-width: 760px)') : null;
    var BREAKPOINT = 760;
    var TAB_NAMES = ['overview', 'comments', 'danmaku'];
    var active = 'overview';
    var mobileApplied = false;
    var revealFrame = 0;
    var stuckFrame = 0;
    var metricFrame = 0;
    var metricsObserved = false;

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

    function measureTabsHeight() {
        return tabsEl && !tabsEl.hidden ? tabsEl.offsetHeight : 0;
    }

    /* While the mini player is active the real player element is fixed in the
       corner, but the spacer keeps its natural slot height. The Danmaku tab
       needs that natural height for the sticky video offset. */
    function measurePlayerHeight() {
        if (spacer && spacer.dataset && spacer.dataset.active === 'true' && spacer.offsetHeight > 0) {
            return spacer.offsetHeight;
        }
        return playerWrap ? playerWrap.offsetHeight : 0;
    }

    function setMetric(name, value) {
        root.style.setProperty(name, value.toFixed(2) + 'px');
    }

    function updateMetrics() {
        metricFrame = 0;
        if (!mobileApplied) return;
        setMetric('--watch-mobile-header-h', measureHeaderHeight());
        setMetric('--watch-player-h', measurePlayerHeight());
        setMetric('--watch-mobile-tabs-h', measureTabsHeight());
    }

    function scheduleMetrics() {
        if (metricFrame) return;
        metricFrame = window.requestAnimationFrame(updateMetrics);
    }

    function syncStuck() {
        stuckFrame = 0;
        if (!mobileApplied) return;
        var stickyTop = active === 'danmaku' ? measurePlayerHeight() : measureHeaderHeight();
        var rect = tabsEl.getBoundingClientRect();
        var stuck = scrollY() > 0 && rect.top <= stickyTop + 0.75;
        tabsEl.classList.toggle('is-stuck', stuck);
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
        body.setAttribute('data-watch-tab', active);
        body.classList.toggle('watch-mobile-dm', mobileApplied && active === 'danmaku');
        /* The phone mini player is allowed only in Overview. In Comments it
           would cover reply forms and comment actions; in Danmaku the real
           player is pinned at the top instead. */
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
        if (summaryPanel) return summaryPanel;
        if (askPanel) return askPanel;
        if (relatedSlot && !relatedSlot.hidden) return relatedSlot;
        if (overviewEmpty && !overviewEmpty.hidden) return overviewEmpty;
        return overviewPanel || tabsEl;
    }

    function revealTarget() {
        if (active === 'comments') return commentsSection;
        if (active === 'danmaku') {
            /* While editing, bring the studio (with its inner list/studio
               switch) directly under the pinned video + tabs instead of the
               composer above it, so the text field is visible immediately. */
            if (studio && !studio.hidden && side) return side;
            return dmPanel;
        }
        return firstOverviewTarget();
    }

    /* Scroll the active section just below the sticky chrome. The actual scroll
       happens on the next frame: switching to Danmaku may hide the mini player
       on the same frame, and the natural player height must be measured first. */
    function revealNow() {
        revealFrame = 0;
        if (!mobileApplied || !isMobile()) return;
        updateMetrics();
        var target = revealTarget();
        if (!target || target.hidden) return;
        var tabsH = measureTabsHeight();
        var stickyH = active === 'danmaku'
            ? measurePlayerHeight() + tabsH
            : measureHeaderHeight() + tabsH;
        var rect = target.getBoundingClientRect();
        var top = Math.max(0, rect.top + scrollY() - stickyH - 8);
        /* When the editor opens, make sure the text field itself is visible
           above the sticky preview/send footer. On short phones (320x568) this
           scrolls the studio slightly further; on 375x667 it is a few pixels. */
        if (active === 'danmaku' && studio && !studio.hidden) {
            var textField = document.getElementById('dmTextInput');
            var footer = document.querySelector('.dm-studio-footer');
            if (textField && textField.offsetParent && footer) {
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

    function focusTab(name) {
        var btn = tabButtons.filter(function (b) { return b.getAttribute('data-watch-tab') === name; })[0];
        if (btn) {
            try { btn.focus({ preventScroll: true }); } catch (err) { btn.focus(); }
        }
    }

    function setActive(name, options) {
        options = options || {};
        var previous = options.initial ? null : active;
        var changed = previous !== name;
        active = name;

        updateTabUi();
        applyTabState();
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

        /* Move the composer, danmaku side (list + studio) and recommendations
           inside the three tab sections. */
        if (bar && dmPanel) dmPanel.insertBefore(bar, dmPanel.firstChild);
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

        tabsEl.hidden = false;
        body.classList.add('watch-mobile-tabs-ready');
        applyTabState();
        syncEditingClass();
        updateMetrics();
        observeMetrics();
        scheduleMetrics();
        scheduleStuck();
    }

    function revertDesktop() {
        if (!mobileApplied) return;
        mobileApplied = false;
        if (revealFrame) { window.cancelAnimationFrame(revealFrame); revealFrame = 0; }

        /* Restore related first: the danmaku side's original next sibling may
           be the recommendations block. */
        restoreNode(origin.related);
        restoreNode(origin.side);
        restoreNode(origin.bar);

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

        tabsEl.hidden = true;
        tabsEl.classList.remove('is-stuck');
        tabsEl.removeAttribute('data-active-tab');
        body.classList.remove('watch-mobile-tabs-ready', 'watch-mobile-comments', 'watch-mobile-dm', 'watch-mobile-dm-editing');
        body.removeAttribute('data-watch-tab');

        root.style.removeProperty('--watch-mobile-header-h');
        root.style.removeProperty('--watch-player-h');
        root.style.removeProperty('--watch-mobile-tabs-h');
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
        version: 1,
        breakpoint: BREAKPOINT,
        tabs: TAB_NAMES.slice(),
        isMobile: function () { return mobileApplied && isMobile(); },
        getActive: function () { return active; },
        activate: activate,
        reveal: reveal,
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

    if (studio && typeof MutationObserver !== 'undefined') {
        var studioWasOpen = !studio.hidden;
        new MutationObserver(function () {
            var open = !studio.hidden;
            syncEditingClass();
            /* Closing the studio (list tab, Esc, after sending) brings the
               composer + danmaku list back under the pinned video. */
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
        if (tabsEl) observer.observe(tabsEl);
    }

    window.addEventListener('scroll', scheduleStuck, { passive: true });
    window.addEventListener('resize', function () {
        handleViewport();
        scheduleMetrics();
        scheduleStuck();
    });
    window.addEventListener('orientationchange', function () {
        scheduleMetrics();
        scheduleStuck();
        reveal();
    });
    if (mq) {
        if (mq.addEventListener) mq.addEventListener('change', handleViewport);
        else if (mq.addListener) mq.addListener(handleViewport);
    }

    handleViewport();
})();
