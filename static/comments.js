(function () {
    'use strict';

    var section = document.getElementById('commentsSection');
    var commentForm = document.getElementById('commentForm');
    var commentComposer = document.getElementById('commentComposer');
    var commentList = document.getElementById('commentList');
    var commentTitle = document.getElementById('commentTitle');
    var commentLoginHint = document.getElementById('commentLoginHint');
    if (!section || !commentList) return;

    var COMMENT_OWNER = section.dataset.owner || '';
    var SETTINGS_KEY = 'mikufans.commentSettings.v1';
    var commentData = [];
    var commentMap = {};
    var commentCount = Number(section.dataset.count) || 0;
    var reactBusy = {};
    var openReplyForm = null;
    var openReplyTrigger = null;
    var commentMenuOpen = false;
    var commentMenuAnchor = null;
    var commentSettingsOpen = false;
    var COMMENTS_POLL_MS = 180000;
    var commentPollTimer = 0;
    var commentSilentTimer = 0;
    var commentRefreshSeq = 0;
    var commentsSignature = '';
    var refreshBtn = document.getElementById('commentRefreshBtn');
    var commentsEtag = section.dataset.commentEtag || '';
    var focusBeforeAction = '';
    var commentRefreshBusy = false;
    var commentDockActive = false;
    var commentDockScheduled = false;
    var commentDockLastKey = '';
    var pendingImages = [];
    var composerStateTimer = 0;
    var commentRefreshKeepOpen = false;
    var imagePickerOpen = false;
    var imagePickerTimer = 0;

    function el(tag, className, text) {
        var node = document.createElement(tag);
        if (className) node.className = className;
        if (text !== undefined) node.textContent = text;
        return node;
    }
    function svgUse(id) {
        var ns = 'http://www.w3.org/2000/svg';
        var svg = document.createElementNS(ns, 'svg');
        svg.setAttribute('class', 'ui-icon');
        svg.setAttribute('aria-hidden', 'true');
        var use = document.createElementNS(ns, 'use');
        use.setAttribute('href', '#' + id);
        svg.appendChild(use);
        return svg;
    }
    function showCommentFlash(text, isError) {
        var host = document.querySelector('.toasts');
        if (!host) {
            host = el('div', 'toasts');
            document.body.appendChild(host);
        }
        var toast = el('div', 'toast' + (isError ? ' error' : ''), text);
        host.appendChild(toast);
        window.setTimeout(function () { toast.classList.add('hide'); }, 3000);
        window.setTimeout(function () { if (toast.parentNode) toast.parentNode.removeChild(toast); }, 4200);
    }
    function focusMainComment() {
        var textarea = document.getElementById('commentText');
        if (textarea) textarea.focus({ preventScroll: true });
    }
    function focusOpenReplyDraft() {
        if (!openReplyForm) return;
        var textarea = openReplyForm.querySelector('textarea');
        if (textarea) textarea.focus({ preventScroll: true });
    }
    function restoreCommentFocus(kind) {
        if (kind === 'main') focusMainComment();
        else if (kind === 'reply') focusOpenReplyDraft();
        else if (kind === 'refresh' && refreshBtn) refreshBtn.focus({ preventScroll: true });
    }
    // Tools, hints and the taller writing area appear only while the user is
    // preparing a comment. Focus inside the form, a non-empty draft, pending
    // images, a file drag, a visible validation error or an in-flight manual
    // refresh keeps the composer expanded; otherwise it is one compact line.
    function composerShouldExpand() {
        if (!commentForm || commentForm.hidden) return false;
        if (commentRefreshKeepOpen) return true;
        // The native file picker takes focus out of the page while it is open;
        // keep the composer expanded for the whole add-image flow instead of
        // collapsing as soon as the textarea blurs.
        if (imagePickerOpen) return true;
        if (commentForm.classList.contains('is-dragging')) return true;
        if (document.activeElement && commentForm.contains(document.activeElement)) return true;
        var input = document.getElementById('commentText');
        if (input && input.value.trim() !== '') return true;
        if (pendingImages.length > 0) return true;
        var errorEl = document.getElementById('commentImageError');
        if (errorEl && !errorEl.hidden) return true;
        return false;
    }
    function syncComposerState() {
        if (!commentForm) return;
        var expand = composerShouldExpand();
        if (commentForm.classList.contains('is-composing') === expand) return;
        commentForm.classList.toggle('is-composing', expand);
        scheduleCommentDockUpdate();
    }
    function scheduleComposerState() {
        if (composerStateTimer) window.clearTimeout(composerStateTimer);
        composerStateTimer = window.setTimeout(function () {
            composerStateTimer = 0;
            syncComposerState();
        }, 0);
    }

    /* ---------------- comment data ---------------- */
    function setComments(rows) {
        commentData = Array.isArray(rows) ? rows : [];
        commentMap = {};
        commentCount = 0;
        (function walk(list) {
            list.forEach(function (c) {
                commentMap[c.id] = c;
                commentCount++;
                if (Array.isArray(c.replies) && c.replies.length) walk(c.replies);
            });
        })(commentData);
        commentsSignature = JSON.stringify(commentData);
    }
    function commentById(id) { return commentMap[id]; }
    function commentEl(id) { return document.getElementById('comment-' + id); }
    function updateCommentCount(delta) {
        commentCount = Math.max(0, commentCount + delta);
        if (commentTitle) commentTitle.textContent = TF('comments.title_count', { count: commentCount });
    }

    /* ---------------- blocked words setting ---------------- */
    var settingsBtn = document.getElementById('commentSettingsBtn');
    var settingsPop = document.getElementById('commentSettings');
    var settingsClose = document.getElementById('commentSettingsClose');
    var blockedChips = document.getElementById('commentBlockedChips');
    var blockedWordInput = document.getElementById('commentBlockedWordInput');
    var blockedWordAdd = document.getElementById('commentBlockedWordAdd');
    var blockedEditor = null;
    var blockedClear = document.getElementById('commentBlockedClear');
    var blockedNote = document.getElementById('commentBlockedNote');
    var commentSettings = loadCommentSettings();
    var blockedWords = parseBlockedWords(commentSettings.blockedWords);

    function loadCommentSettings() {
        try {
            var raw = JSON.parse(window.localStorage.getItem(SETTINGS_KEY) || '{}');
            return { blockedWords: typeof raw.blockedWords === 'string' ? raw.blockedWords.slice(0, 2000) : '' };
        } catch (err) {
            return { blockedWords: '' };
        }
    }
    function saveCommentSettings() {
        try { window.localStorage.setItem(SETTINGS_KEY, JSON.stringify({ blockedWords: commentSettings.blockedWords })); } catch (err) {}
    }
    function parseBlockedWords(text) {
        var seen = {};
        return String(text || '').split(/[\n,，;；]+/).map(function (word) {
            return word.trim().toLowerCase();
        }).filter(function (word) {
            if (!word || seen[word]) return false;
            seen[word] = true;
            return true;
        });
    }
    function applyCommentFilters() {
        var nodes = commentList.querySelectorAll('.comment');
        nodes.forEach(function (node) {
            var content = (node.dataset.content || '').toLowerCase();
            var blocked = blockedWords.some(function (word) { return content.indexOf(word) !== -1; });
            node.classList.toggle('is-blocked', blocked);
        });
        var hidden = 0;
        nodes.forEach(function (node) {
            if (node.classList.contains('is-blocked') || node.closest('.comment.is-blocked')) hidden++;
        });
        if (blockedNote) {
            blockedNote.hidden = hidden === 0;
            blockedNote.textContent = hidden > 0 ? TF('comments.blocked_hidden', { count: hidden }) : '';
        }
        if (hidden > 0 && commentMenuOpen) closeCommentMenu(false);
    }
    function setCommentSettingsOpen(wantOpen, restoreFocus) {
        if (!settingsPop || !settingsBtn) return;
        if (wantOpen) {
            closeCommentMenu(false);
            closeReplyForm(false);
            if (blockedEditor) blockedEditor.setValue(commentSettings.blockedWords, true);
            settingsPop.hidden = false;
            commentSettingsOpen = true;
            settingsBtn.setAttribute('aria-expanded', 'true');
            if (blockedEditor) blockedEditor.focus();
        } else {
            if (!commentSettingsOpen) return;
            if (blockedEditor) blockedEditor.commitPending();
            settingsPop.hidden = true;
            commentSettingsOpen = false;
            settingsBtn.setAttribute('aria-expanded', 'false');
            if (restoreFocus) settingsBtn.focus({ preventScroll: true });
        }
    }
    if (settingsBtn && settingsPop) {
        if (blockedChips && blockedWordInput && window.initBlockedWordsEditor) {
            blockedEditor = window.initBlockedWordsEditor({
                chips: blockedChips,
                input: blockedWordInput,
                addBtn: blockedWordAdd,
                initial: commentSettings.blockedWords,
                removeAria: function (word) { return TF('blocked.remove_aria', { word: word }); },
                onChange: function (words, serialized) {
                    commentSettings.blockedWords = serialized;
                    blockedWords = parseBlockedWords(serialized);
                    saveCommentSettings();
                    applyCommentFilters();
                }
            });
        }
        settingsBtn.addEventListener('click', function () {
            if (commentSettingsOpen) setCommentSettingsOpen(false, true); else setCommentSettingsOpen(true, false);
        });
        if (settingsClose) settingsClose.addEventListener('click', function () { setCommentSettingsOpen(false, true); });
        if (blockedClear) {
            blockedClear.addEventListener('click', function () {
                if (blockedEditor) {
                    blockedEditor.clear();
                    blockedEditor.focus();
                }
            });
        }
        if (blockedNote) blockedNote.addEventListener('click', function (event) {
            event.stopPropagation();
            setCommentSettingsOpen(true, false);
        });
        document.addEventListener('click', function (event) {
            if (commentSettingsOpen && !settingsPop.contains(event.target) && !settingsBtn.contains(event.target)) {
                setCommentSettingsOpen(false, false);
            }
        });
    }

    /* ---------------- comment menu ---------------- */
    var commentMenu = el('div', 'comment-menu');
    commentMenu.id = 'commentMenu';
    commentMenu.setAttribute('role', 'menu');
    commentMenu.hidden = true;
    document.body.appendChild(commentMenu);

    function closeCommentMenu(restoreFocus) {
        if (!commentMenuOpen) return;
        commentMenuOpen = false;
        commentMenu.hidden = true;
        if (commentMenuAnchor) commentMenuAnchor.setAttribute('aria-expanded', 'false');
        var anchor = commentMenuAnchor;
        commentMenuAnchor = null;
        if (restoreFocus && anchor && document.contains(anchor)) anchor.focus({ preventScroll: true });
    }
    function positionCommentMenu(anchor) {
        var margin = 8;
        var rect = anchor.getBoundingClientRect();
        var width = commentMenu.offsetWidth;
        var height = commentMenu.offsetHeight;
        var left = Math.min(Math.max(margin, rect.right - width), Math.max(margin, window.innerWidth - width - margin));
        var top = rect.bottom + 6;
        if (top + height > window.innerHeight - margin) top = rect.top - height - 6;
        top = Math.min(Math.max(margin, top), Math.max(margin, window.innerHeight - height - margin));
        commentMenu.style.left = Math.round(left) + 'px';
        commentMenu.style.top = Math.round(top) + 'px';
    }
    function commentMenuItems() {
        return Array.prototype.slice.call(commentMenu.querySelectorAll('.comment-menu-item'));
    }
    function addCommentMenuItem(label, onClick, danger, separatorBefore) {
        if (separatorBefore) commentMenu.appendChild(el('div', 'comment-menu-sep'));
        var item = el('button', 'comment-menu-item' + (danger ? ' is-danger' : ''), label);
        item.type = 'button';
        item.setAttribute('role', 'menuitem');
        item.addEventListener('click', function (event) {
            event.stopPropagation();
            onClick();
        });
        commentMenu.appendChild(item);
    }
    function openCommentMenu(id, anchor) {
        var c = commentById(id);
        if (!c) return;
        closeCommentMenu(false);
        setCommentSettingsOpen(false, false);
        commentMenu.textContent = '';
        if (c.can_pin) {
            addCommentMenuItem(c.pinned ? T('comments.unpin') : T('comments.pin'), function () {
                closeCommentMenu(false);
                toggleCommentPin(id);
            }, false, false);
        }
        addCommentMenuItem(T('comments.copy_link'), function () {
            closeCommentMenu(false);
            copyCommentLink(id);
        }, false, false);
        if (c.can_delete) {
            addCommentMenuItem(T('common.delete'), function () {
                closeCommentMenu(false);
                deleteComment(id);
            }, true, false);
        }
        addCommentMenuItem(T('comments.set_blocked'), function () {
            closeCommentMenu(false);
            setCommentSettingsOpen(true, false);
        }, false, true);
        commentMenu.hidden = false;
        commentMenuOpen = true;
        commentMenuAnchor = anchor;
        anchor.setAttribute('aria-expanded', 'true');
        positionCommentMenu(anchor);
        var first = commentMenuItems()[0];
        if (first) first.focus({ preventScroll: true });
    }
    commentMenu.addEventListener('keydown', function (event) {
        var items = commentMenuItems();
        var index = items.indexOf(document.activeElement);
        if (event.key === 'ArrowDown') { event.preventDefault(); if (items.length) items[(index + 1 + items.length) % items.length].focus(); }
        else if (event.key === 'ArrowUp') { event.preventDefault(); if (items.length) items[(index - 1 + items.length) % items.length].focus(); }
        else if (event.key === 'Home') { event.preventDefault(); if (items[0]) items[0].focus(); }
        else if (event.key === 'End') { event.preventDefault(); if (items.length) items[items.length - 1].focus(); }
        else if (event.key === 'Tab') closeCommentMenu(false);
    });
    document.addEventListener('click', function (event) {
        if (!commentMenuOpen) return;
        if (commentMenu.contains(event.target)) return;
        if (commentMenuAnchor && commentMenuAnchor.contains(event.target)) return;
        closeCommentMenu(false);
    });
    document.addEventListener('keydown', function (event) {
        if (event.key !== 'Escape') return;
        if (commentMenuOpen) {
            event.preventDefault();
            closeCommentMenu(true);
        } else if (commentSettingsOpen) {
            event.preventDefault();
            setCommentSettingsOpen(false, true);
        }
    });
    function keepCommentMenuPosition() {
        if (!commentMenuOpen || !commentMenuAnchor) return;
        var rect = commentMenuAnchor.getBoundingClientRect();
        if (rect.bottom < 0 || rect.top > window.innerHeight) {
            closeCommentMenu(false);
            return;
        }
        positionCommentMenu(commentMenuAnchor);
    }
    window.addEventListener('scroll', keepCommentMenuPosition, true);
    window.addEventListener('resize', keepCommentMenuPosition);

    /* ---------------- comment rendering ---------------- */
    function buildCommentActions(c) {
        var actions = el('div', 'comment-actions');
        function reactionButton(kind, labelKey, active, count) {
            var button = el('button', 'comment-act comment-' + kind + (active ? ' is-active' : ''));
            button.type = 'button';
            button.dataset.commentAction = kind;
            button.dataset.id = String(c.id);
            button.setAttribute('aria-label', T(labelKey));
            button.setAttribute('aria-pressed', active ? 'true' : 'false');
            button.appendChild(svgUse('i-thumb'));
            var countEl = el('span', 'comment-' + kind + '-count', String(count || 0));
            button.appendChild(countEl);
            return button;
        }
        actions.appendChild(reactionButton('like', 'comments.like', c.user_reaction === 1, c.likes));
        actions.appendChild(reactionButton('dislike', 'comments.dislike', c.user_reaction === -1, c.dislikes));
        var reply = el('button', 'comment-act comment-reply-btn', T('comments.reply'));
        reply.type = 'button';
        reply.dataset.commentAction = 'reply';
        reply.dataset.id = String(c.id);
        reply.setAttribute('aria-label', T('comments.reply'));
        actions.appendChild(reply);
        actions.appendChild(el('span', 'comment-actions-spacer'));
        var more = el('button', 'comment-act comment-more');
        more.type = 'button';
        more.dataset.commentAction = 'more';
        more.dataset.id = String(c.id);
        more.setAttribute('aria-label', T('comments.more_actions'));
        more.setAttribute('aria-haspopup', 'menu');
        more.setAttribute('aria-expanded', 'false');
        more.appendChild(svgUse('i-more'));
        actions.appendChild(more);
        return actions;
    }

    function staticMediaUrl(rel) {
        rel = String(rel || '');
        if (!rel) return '';
        if (rel.charAt(0) === '/' || /^https?:\/\//i.test(rel)) return rel;
        return '/static/' + rel;
    }

    // Legacy comments only have c.image. New comments carry all images in
    // c.images; the server also fills that array for migrated single-image rows.
    function commentImageList(c) {
        var images = [];
        if (Array.isArray(c.images)) {
            images = c.images.filter(function (image) {
                return image && (image.thumb || image.preview || image.original);
            }).map(function (image) {
                var original = staticMediaUrl(image.original || image.preview || image.thumb);
                var preview = staticMediaUrl(image.preview || image.original || image.thumb);
                var thumb = staticMediaUrl(image.thumb || image.preview || image.original);
                return {
                    thumb: thumb || preview || original,
                    preview: preview || thumb || original,
                    original: original || preview || thumb,
                    width: Number(image.width) || 0,
                    height: Number(image.height) || 0,
                    animated: !!image.animated
                };
            });
        }
        if (!images.length && c.image) {
            var legacy = staticMediaUrl(c.image);
            images = [{ thumb: legacy, preview: legacy, original: legacy, width: 0, height: 0, animated: /\.gif(?:$|\?)/i.test(legacy) }];
        }
        return images;
    }

    function buildCommentImages(c) {
        var images = commentImageList(c);
        if (!images.length) return null;
        var host = el('div', 'comment-images');
        host.dataset.count = String(images.length);
        images.forEach(function (image, index) {
            var button = el('button', 'comment-image-btn');
            button.type = 'button';
            button.dataset.galleryIndex = String(index);
            button.dataset.thumb = image.thumb;
            button.dataset.preview = image.preview;
            button.dataset.original = image.original;
            if (image.width) button.dataset.width = String(image.width);
            if (image.height) button.dataset.height = String(image.height);
            if (image.animated) button.dataset.animated = 'true';
            button.setAttribute('aria-label', TF('comments.image_alt', { index: index + 1 }));
            var img = el('img', 'comment-thumb');
            img.src = image.thumb;
            img.alt = '';
            img.loading = 'lazy';
            img.decoding = 'async';
            if (image.width) img.width = image.width;
            if (image.height) img.height = image.height;
            button.appendChild(img);
            if (image.animated) {
                var badge = el('span', 'comment-gif-badge', 'GIF');
                badge.setAttribute('aria-hidden', 'true');
                button.appendChild(badge);
            }
            host.appendChild(button);
        });
        return host;
    }

    function openCommentGallery(button) {
        var host = button.closest ? button.closest('.comment-images') : null;
        var buttons = host ? Array.prototype.slice.call(host.querySelectorAll('.comment-image-btn')) : [button];
        var index = buttons.indexOf(button);
        if (index < 0) index = 0;
        var items = buttons.map(function (item) {
            return {
                thumb: item.dataset.thumb || '',
                preview: item.dataset.preview || item.dataset.thumb || '',
                original: item.dataset.original || item.dataset.preview || item.dataset.thumb || '',
                width: Number(item.dataset.width) || 0,
                height: Number(item.dataset.height) || 0,
                animated: item.dataset.animated === 'true'
            };
        });
        if (typeof window.openImageGallery === 'function') {
            window.openImageGallery(items, index, button);
        } else if (window.openLightbox && items[index]) {
            window.openLightbox(items[index].preview);
        }
    }

    function buildComment(c) {
        var article = el('article', 'comment' + (c.parent_id ? ' comment-reply' : '') + (c.pinned ? ' comment-pinned' : ''));
        var authorName = c.display_name || c.username || '';
        article.id = 'comment-' + c.id;
        article.dataset.id = String(c.id);
        article.dataset.parentId = String(c.parent_id || 0);
        article.dataset.username = c.username || '';
        article.dataset.content = c.content || '';
        article.dataset.pinned = c.pinned ? '1' : '0';
        article.setAttribute('role', 'listitem');
        if (c.username) {
            var avatar = el('button', 'avatar-link');
            avatar.type = 'button';
            avatar.dataset.userPreview = c.username;
            avatar.setAttribute('aria-haspopup', 'dialog');
            avatar.setAttribute('aria-label', TF('user_preview.open', { name: authorName }));
            var avatarImg = el('img', 'avatar');
            avatarImg.src = '/avatar/' + encodeURIComponent(c.username);
            avatarImg.alt = '';
            avatarImg.loading = 'lazy';
            avatar.appendChild(avatarImg);
            article.appendChild(avatar);
        }
        var main = el('div', 'comment-main');
        var head = el('div', 'comment-head');
        if (c.username) {
            var name = el('button', 'user-name-trigger');
            name.type = 'button';
            name.dataset.userPreview = c.username;
            name.setAttribute('aria-haspopup', 'dialog');
            name.setAttribute('aria-label', TF('user_preview.open', { name: authorName }));
            name.appendChild(el('b', '', authorName));
            head.appendChild(name);
        } else {
            head.appendChild(el('b', '', 'anonymous'));
        }
        if (c.pinned) head.appendChild(el('span', 'comment-pin-badge', T('comments.pinned')));
        head.appendChild(el('span', 'muted', c.created_at || ''));
        main.appendChild(head);
        if (c.reply_to) main.appendChild(el('p', 'comment-reply-to', TF('comments.reply_to', { name: c.reply_to_name || c.reply_to })));
        if (c.content) main.appendChild(el('p', 'comment-content', c.content));
        var imagesEl = buildCommentImages(c);
        if (imagesEl) main.appendChild(imagesEl);
        main.appendChild(buildCommentActions(c));
        if (Array.isArray(c.replies) && c.replies.length) {
            var replies = el('div', 'comment-replies');
            replies.setAttribute('role', 'list');
            c.replies.forEach(function (reply) { replies.appendChild(buildComment(reply)); });
            main.appendChild(replies);
        }
        article.appendChild(main);
        return article;
    }

    function updateCommentReactionDOM(id) {
        var c = commentById(id);
        var article = commentEl(id);
        if (!c || !article) return;
        [['like', 1], ['dislike', -1]].forEach(function (pair) {
            var kind = pair[0];
            var active = c.user_reaction === pair[1];
            var button = article.querySelector('.comment-actions .comment-' + kind);
            if (!button) return;
            button.classList.toggle('is-active', active);
            button.setAttribute('aria-pressed', active ? 'true' : 'false');
            var count = button.querySelector('.comment-' + kind + '-count');
            if (count) count.textContent = String(kind === 'like' ? c.likes : c.dislikes);
        });
    }

    /* ---------------- reply draft helpers ---------------- */
    function captureReplyDraft() {
        if (!openReplyForm) return null;
        var textarea = openReplyForm.querySelector('textarea');
        var trigger = openReplyTrigger;
        var targetId = trigger && trigger.dataset ? trigger.dataset.id : '';
        if (!targetId) return null;
        return {
            targetId: targetId,
            text: textarea ? textarea.value : '',
            start: textarea ? textarea.selectionStart : 0,
            end: textarea ? textarea.selectionEnd : 0,
            focused: !!textarea && document.activeElement === textarea
        };
    }
    function restoreReplyDraft(draft) {
        if (!draft || !draft.targetId || !CURRENT_USER || !commentById(draft.targetId)) return;
        startReply(Number(draft.targetId));
        if (!openReplyForm) return;
        var textarea = openReplyForm.querySelector('textarea');
        if (!textarea) return;
        textarea.value = draft.text || '';
        try { textarea.setSelectionRange(draft.start, draft.end); } catch (err) {}
        if (draft.focused) textarea.focus({ preventScroll: true });
    }

    /* ---------------- comment actions ---------------- */
    function openCommentLogin() {
        if (window.openLoginModal) {
            window.openLoginModal({ message: T('comments.login_action') });
        } else {
            alert(T('comments.login_action'));
        }
    }
    async function reactToComment(id, kind) {
        if (!CURRENT_USER) { openCommentLogin(); return; }
        var c = commentById(id);
        if (!c || reactBusy[id]) return;
        var desired = kind === 'like'
            ? (c.user_reaction === 1 ? 'none' : 'like')
            : (c.user_reaction === -1 ? 'none' : 'dislike');
        reactBusy[id] = true;
        try {
            var res = await fetch('/api/comments/' + encodeURIComponent(FILENAME) + '/' + id + '/react', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'Accept': 'application/json' },
                body: JSON.stringify({ reaction: desired })
            });
            var data = await res.json().catch(function () { return {}; });
            if (!res.ok) {
                if (res.status === 401) openCommentLogin();
                else alert(data.error || T('comments.react_failed'));
                return;
            }
            c.likes = data.likes;
            c.dislikes = data.dislikes;
            c.user_reaction = data.user_reaction;
            updateCommentReactionDOM(id);
        } catch (err) {
            alert(T('comments.react_failed'));
        } finally {
            delete reactBusy[id];
        }
    }

    /* The list is rebuilt in place when comments change. Remember the comments
       that are visible in the viewport and restore their position afterwards:
       new comments still land at the top of the list (or inside their thread)
       silently, but whatever the reader is looking at does not move. */
    function captureCommentScrollAnchor() {
        var anchors = [];
        // While the writer is focused in the inline composer, the composer is
        // the anchor: it sits above the list and this rebuild never moves it.
        // Compensating for comments below would push the box they are typing
        // in up the page. A docked composer is fixed and does not need this.
        if (commentForm && !commentForm.hidden && !commentForm.classList.contains('is-docked')
                && document.activeElement && commentForm.contains(document.activeElement)) {
            return anchors;
        }
        var viewport = window.innerHeight || document.documentElement.clientHeight || 0;
        var nodes = commentList.querySelectorAll('.comment');
        for (var i = 0; i < nodes.length; i++) {
            var node = nodes[i];
            if (!node.id || node.id.indexOf('comment-') !== 0) continue;
            var rect = node.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) continue;
            if (rect.bottom <= 0 || rect.top >= viewport) continue;
            anchors.push({ id: node.id.slice(8), top: rect.top });
            if (anchors.length >= 8) break;
        }
        return anchors;
    }
    function restoreCommentScrollAnchor(anchors) {
        if (!anchors || !anchors.length) return;
        for (var i = 0; i < anchors.length; i++) {
            var node = document.getElementById('comment-' + anchors[i].id);
            if (!node) continue;
            var rect = node.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) continue;
            var delta = rect.top - anchors[i].top;
            if (Math.abs(delta) > 0.5) window.scrollBy(0, delta);
            return;
        }
    }
    async function refreshComments(options) {
        options = options || {};
        var seq = ++commentRefreshSeq;
        try {
            var headers = { 'Accept': 'application/json' };
            if (commentsEtag) headers['If-None-Match'] = commentsEtag;
            var res = await fetch('/api/comments/' + encodeURIComponent(FILENAME), {
                headers: headers,
                cache: 'no-store'
            });
            if (seq !== commentRefreshSeq) return false;
            if (res.status === 304) {
                restoreCommentFocus(options.restoreFocus);
                return true;
            }
            if (!res.ok) return false;
            var nextEtag = res.headers.get('ETag') || '';
            var rows = await res.json();
            if (seq !== commentRefreshSeq) return false;
            if (!Array.isArray(rows)) return false;
            if (nextEtag) commentsEtag = nextEtag;
            if (JSON.stringify(rows) === commentsSignature) {
                restoreCommentFocus(options.restoreFocus);
                return true;
            }
            var draft = options.preserveDraft ? captureReplyDraft() : null;
            var anchors = captureCommentScrollAnchor();
            closeReplyForm(false);
            closeCommentMenu(false);
            setComments(rows);
            commentList.textContent = '';
            commentData.forEach(function (c) { commentList.appendChild(buildComment(c)); });
            updateCommentCount(0);
            applyCommentFilters();
            restoreReplyDraft(draft);
            if (options.restoreFocus === 'main') focusMainComment();
            else if (options.restoreFocus === 'reply' && !draft) focusOpenReplyDraft();
            else if (options.restoreFocus === 'refresh') restoreCommentFocus(options.restoreFocus);
            restoreCommentScrollAnchor(anchors);
            scheduleCommentDockUpdate();
            return true;
        } catch (err) {
            return false;
        }
    }
    function closeReplyForm(restoreFocus) {
        if (!openReplyForm) return;
        var trigger = openReplyTrigger;
        var form = openReplyForm;
        openReplyForm = null;
        openReplyTrigger = null;
        if (form.parentNode) form.parentNode.removeChild(form);
        if (restoreFocus && trigger && document.contains(trigger)) trigger.focus({ preventScroll: true });
    }
    function startReply(id) {
        var c = commentById(id);
        if (!c) return;
        closeCommentMenu(false);
        setCommentSettingsOpen(false, false);
        if (!CURRENT_USER) { openCommentLogin(); return; }
        closeReplyForm(false);
        var article = commentEl(id);
        var main = article ? article.querySelector(':scope > .comment-main') : null;
        if (!main) return;
        var form = el('form', 'reply-form');
        form.dataset.parent = String(c.parent_id > 0 ? c.parent_id : c.id);
        form.dataset.replyTo = c.parent_id > 0 ? c.username : '';
        var replyTargetName = c.display_name || c.username;
        form.appendChild(el('p', 'reply-form-label', TF('comments.reply_to', { name: replyTargetName })));
        var textarea = el('textarea');
        textarea.maxLength = 500;
        textarea.placeholder = T('comments.reply_placeholder');
        textarea.setAttribute('aria-label', TF('comments.reply_to', { name: replyTargetName }));
        textarea.required = true;
        form.appendChild(textarea);
        var row = el('div', 'reply-form-actions');
        var cancel = el('button', 'btn ghost small reply-cancel', T('common.cancel'));
        cancel.type = 'button';
        var send = el('button', 'btn primary small', T('comments.reply_send'));
        send.type = 'submit';
        row.appendChild(cancel);
        row.appendChild(send);
        form.appendChild(row);
        var trigger = article.querySelector('.comment-reply-btn');
        openReplyForm = form;
        openReplyTrigger = trigger;
        main.appendChild(form);
        cancel.addEventListener('click', function () { closeReplyForm(true); });
        textarea.addEventListener('keydown', function (event) {
            if (event.key === 'Escape') {
                event.preventDefault();
                event.stopPropagation();
                closeReplyForm(true);
            }
        });
        form.addEventListener('submit', async function (event) {
            event.preventDefault();
            var text = textarea.value.trim();
            if (!text || send.disabled) return;
            send.disabled = true;
            var fd = new FormData();
            fd.append('content', text);
            fd.append('parent_id', form.dataset.parent);
            if (form.dataset.replyTo) fd.append('reply_to', form.dataset.replyTo);
            try {
                var res = await fetch('/api/comments/' + encodeURIComponent(FILENAME), { method: 'POST', body: fd });
                var data = await res.json().catch(function () { return {}; });
                if (!res.ok) {
                    alert(data.error || T('comments.reply_failed'));
                    send.disabled = false;
                    textarea.focus();
                    return;
                }
                await refreshComments();
            } catch (err) {
                alert(T('comments.reply_failed'));
                send.disabled = false;
            }
        });
        textarea.focus({ preventScroll: true });
        form.scrollIntoView({ block: 'nearest' });
    }
    async function toggleCommentPin(id) {
        var c = commentById(id);
        if (!c) return;
        var next = !c.pinned;
        try {
            var res = await fetch('/api/comments/' + encodeURIComponent(FILENAME) + '/' + id + '/pin', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'Accept': 'application/json' },
                body: JSON.stringify({ pinned: next })
            });
            var data = await res.json().catch(function () { return {}; });
            if (!res.ok) { alert(data.error || T('comments.pin_failed')); return; }
            await refreshComments({ preserveDraft: true });
            showCommentFlash(next ? T('comments.pin_success') : T('comments.unpin_success'));
            var moved = commentEl(id);
            if (moved) moved.scrollIntoView({ block: 'nearest' });
        } catch (err) {
            alert(T('comments.pin_failed'));
        }
    }
    async function deleteComment(id) {
        var c = commentById(id);
        if (!c) return;
        if (!confirm(T('comments.delete_confirm'))) return;
        try {
            var res = await fetch('/api/comments/' + encodeURIComponent(FILENAME) + '/' + id + '/delete', { method: 'POST' });
            var data = await res.json().catch(function () { return {}; });
            if (!res.ok) { alert(data.error || T('comments.delete_failed')); return; }
            await refreshComments({ preserveDraft: true });
            showCommentFlash(T('comments.deleted'));
        } catch (err) {
            alert(T('comments.delete_failed'));
        }
    }
    function legacyCopy(text) {
        var area = document.createElement('textarea');
        area.value = text;
        area.setAttribute('readonly', '');
        area.style.position = 'fixed';
        area.style.opacity = '0';
        document.body.appendChild(area);
        area.select();
        var ok = false;
        try { ok = document.execCommand('copy'); } catch (err) {}
        if (area.parentNode) area.parentNode.removeChild(area);
        return ok;
    }
    function copyCommentLink(id) {
        var link = window.location.origin + window.location.pathname + '#comment-' + id;
        var finish = function (ok) {
            if (ok) showCommentFlash(T('comments.link_copied'));
            else if (legacyCopy(link)) showCommentFlash(T('comments.link_copied'));
            else alert(T('comments.copy_failed'));
        };
        if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(link).then(function () { finish(true); }, function () { finish(false); });
        } else {
            finish(false);
        }
    }

    /* ---------------- listeners ---------------- */
    if (commentForm) {
        var imageInput = document.getElementById('commentImage');
        var addImageControl = commentForm.querySelector('.comment-add-image');
        var pendingHost = document.getElementById('commentPending');
        var imageCountEl = document.getElementById('commentImageCount');
        var imageErrorEl = document.getElementById('commentImageError');
        var dragDepth = 0;
        var MAX_PENDING_IMAGES = Math.max(1, Number(commentForm.getAttribute('data-max-images')) || 9);
        var MAX_IMAGE_BYTES = Math.max(1, Number(commentForm.getAttribute('data-max-bytes')) || 5 * 1024 * 1024);
        var SUPPORTED_TYPES = { 'image/png': 1, 'image/jpeg': 1, 'image/gif': 1, 'image/webp': 1 };
        var IMAGE_EXTS = { png: 1, jpg: 1, jpeg: 1, gif: 1, webp: 1 };
        var OTHER_IMAGE_EXTS = { bmp: 1, svg: 1, tif: 1, tiff: 1, heic: 1, heif: 1, avif: 1, ico: 1 };

        function fileType(file) {
            var type = String((file && file.type) || '').toLowerCase();
            return type === 'image/jpg' ? 'image/jpeg' : type;
        }
        function fileExt(file) {
            var match = /\.([a-z0-9]+)$/i.exec(String((file && file.name) || ''));
            return match ? match[1].toLowerCase() : '';
        }
        function looksLikeImage(file) {
            return /^image\//i.test(fileType(file)) || !!IMAGE_EXTS[fileExt(file)] || !!OTHER_IMAGE_EXTS[fileExt(file)];
        }
        function supportedImage(file) {
            var type = fileType(file);
            if (type) return !!SUPPORTED_TYPES[type];
            return !!IMAGE_EXTS[fileExt(file)];
        }
        function showPendingError(message) {
            if (!imageErrorEl) {
                if (message) window.alert(message);
                return;
            }
            imageErrorEl.textContent = message || '';
            imageErrorEl.hidden = !message;
            syncComposerState();
            scheduleCommentDockUpdate();
        }
        function clearPendingError() { showPendingError(''); }
        // The add-image control opens the browser's native file dialog, which
        // pulls focus out of the page (often to <body>). Hold the composing
        // state while that dialog is open, then return focus to the draft so
        // the composer never collapses just from clicking Add images.
        function focusComposerAfterPicker() {
            var active = document.activeElement;
            if (active && commentForm.contains(active) && active !== imageInput) return;
            if (active && active !== document.body && active !== document.documentElement
                    && active !== imageInput && !commentForm.contains(active)) {
                return;
            }
            var draft = document.getElementById('commentText');
            if (!draft || draft.disabled || draft.readOnly) return;
            try { draft.focus({ preventScroll: true }); } catch (err) {
                try { draft.focus(); } catch (err2) {}
            }
        }
        function holdImagePicker() {
            imagePickerOpen = true;
            if (imagePickerTimer) window.clearTimeout(imagePickerTimer);
            // Safety net for browsers that never report the dialog result.
            imagePickerTimer = window.setTimeout(function () {
                imagePickerTimer = 0;
                if (!imagePickerOpen) return;
                imagePickerOpen = false;
                syncComposerState();
            }, 15000);
            syncComposerState();
        }
        function releaseImagePicker() {
            if (!imagePickerOpen) return;
            imagePickerOpen = false;
            if (imagePickerTimer) {
                window.clearTimeout(imagePickerTimer);
                imagePickerTimer = 0;
            }
            focusComposerAfterPicker();
            syncComposerState();
        }
        function scheduleImagePickerRelease() {
            if (!imagePickerOpen) return;
            window.setTimeout(function () {
                if (imagePickerOpen) releaseImagePicker();
            }, 180);
        }
        function renderPending() {
            if (imageCountEl) {
                imageCountEl.textContent = pendingImages.length
                    ? TF('comments.image_count', { current: pendingImages.length, max: MAX_PENDING_IMAGES })
                    : '';
            }
            syncComposerState();
            if (!pendingHost) return;
            pendingHost.textContent = '';
            pendingHost.hidden = pendingImages.length === 0;
            pendingImages.forEach(function (item, index) {
                var tile = el('div', 'comment-pending-item');
                var preview = el('img');
                preview.src = item.url;
                preview.alt = '';
                tile.appendChild(preview);
                var remove = el('button', 'comment-pending-remove', '\u00d7');
                remove.type = 'button';
                remove.dataset.pendingRemove = String(index);
                remove.setAttribute('aria-label', TF('comments.image_remove', { index: index + 1 }));
                tile.appendChild(remove);
                pendingHost.appendChild(tile);
            });
            scheduleCommentDockUpdate();
        }
        commentForm.addEventListener('focusin', syncComposerState);
        commentForm.addEventListener('focusout', scheduleComposerState);
        var mainCommentInput = document.getElementById('commentText');
        if (mainCommentInput) mainCommentInput.addEventListener('input', syncComposerState);
        if (addImageControl) {
            addImageControl.addEventListener('pointerdown', holdImagePicker);
            addImageControl.addEventListener('click', holdImagePicker);
            addImageControl.addEventListener('keydown', function (event) {
                if (event.key === 'Enter' || event.key === ' ') holdImagePicker();
            });
        }
        if (imageInput) {
            imageInput.addEventListener('click', holdImagePicker);
            imageInput.addEventListener('cancel', releaseImagePicker);
        }
        // Returning from the native dialog focuses the window again; release
        // shortly after so a following change event (file chosen) is handled
        // first. If the user cancelled, focus returns to the draft and the
        // composer stays expanded instead of dropping to the compact state.
        window.addEventListener('focus', scheduleImagePickerRelease);
        function clearPendingImages() {
            pendingImages.forEach(function (item) {
                if (!item.url) return;
                try { URL.revokeObjectURL(item.url); } catch (err) {}
            });
            pendingImages = [];
            renderPending();
        }
        function addFiles(fileList) {
            var files = Array.prototype.slice.call(fileList || []);
            if (!files.length) return;
            clearPendingError();
            var accepted = [];
            var tooLarge = false, unsupported = false, notImage = false, overLimit = false;
            files.forEach(function (file) {
                if (!file) return;
                if (!supportedImage(file)) {
                    if (looksLikeImage(file)) unsupported = true;
                    else notImage = true;
                    return;
                }
                if (file.size > MAX_IMAGE_BYTES) { tooLarge = true; return; }
                if (pendingImages.length + accepted.length >= MAX_PENDING_IMAGES) { overLimit = true; return; }
                accepted.push(file);
            });
            accepted.forEach(function (file) {
                pendingImages.push({ file: file, url: URL.createObjectURL(file) });
            });
            if (accepted.length) renderPending();
            if (tooLarge) showPendingError(TF('comments.image_too_large', { size: Math.round(MAX_IMAGE_BYTES / (1024 * 1024)) }));
            else if (unsupported) showPendingError(T('comments.image_invalid'));
            else if (notImage) showPendingError(T('comments.image_only'));
            else if (overLimit) {
                showPendingError(accepted.length
                    ? TF('comments.image_limit_kept', { count: MAX_PENDING_IMAGES })
                    : TF('comments.image_limit', { count: MAX_PENDING_IMAGES }));
            }
        }
        function hasFileDrag(event) {
            var dt = event && event.dataTransfer;
            if (!dt) return false;
            if (dt.types) {
                for (var i = 0; i < dt.types.length; i++) {
                    if (String(dt.types[i]).toLowerCase() === 'files') return true;
                }
            }
            return !!(dt.files && dt.files.length);
        }
        if (imageInput) {
            imageInput.addEventListener('change', function () {
                addFiles(imageInput.files);
                imageInput.value = '';
                // addFiles has already rendered pending images (which also keep
                // the composer expanded); release the picker hold and hand focus
                // back to the draft.
                releaseImagePicker();
            });
        }
        if (pendingHost) {
            pendingHost.addEventListener('click', function (event) {
                var button = event.target.closest ? event.target.closest('[data-pending-remove]') : null;
                if (!button) return;
                var index = Number(button.dataset.pendingRemove);
                if (!isFinite(index) || index < 0 || index >= pendingImages.length) return;
                var removed = pendingImages.splice(index, 1)[0];
                if (removed && removed.url) {
                    try { URL.revokeObjectURL(removed.url); } catch (err) {}
                }
                clearPendingError();
                renderPending();
                var focusTarget = pendingImages.length
                    ? pendingHost.querySelector('[data-pending-remove="' + Math.min(index, pendingImages.length - 1) + '"]')
                    : document.getElementById('commentText');
                if (focusTarget) focusTarget.focus({ preventScroll: true });
            });
        }
        // File drags are accepted anywhere on the comment form. Only drags that
        // actually carry files are intercepted, so dragging text still works.
        commentForm.addEventListener('dragenter', function (event) {
            if (!hasFileDrag(event)) return;
            event.preventDefault();
            dragDepth++;
            commentForm.classList.add('is-dragging');
            syncComposerState();
        });
        commentForm.addEventListener('dragover', function (event) {
            if (!hasFileDrag(event)) return;
            event.preventDefault();
            try { event.dataTransfer.dropEffect = 'copy'; } catch (err) {}
            commentForm.classList.add('is-dragging');
        });
        commentForm.addEventListener('dragleave', function () {
            if (!commentForm.classList.contains('is-dragging')) return;
            dragDepth = Math.max(0, dragDepth - 1);
            if (dragDepth === 0) {
                commentForm.classList.remove('is-dragging');
                syncComposerState();
            }
        });
        commentForm.addEventListener('drop', function (event) {
            if (!hasFileDrag(event)) return;
            event.preventDefault();
            dragDepth = 0;
            commentForm.classList.remove('is-dragging');
            syncComposerState();
            var files = event.dataTransfer && event.dataTransfer.files
                ? Array.prototype.slice.call(event.dataTransfer.files)
                : [];
            if (files.length) addFiles(files);
        });
        // Pasting a copied image or screenshot adds it to the pending list.
        // Text-only pastes are left alone so normal text editing is unchanged.
        commentForm.addEventListener('paste', function (event) {
            var clipboard = event.clipboardData;
            if (!clipboard) return;
            var files = [];
            if (clipboard.items) {
                Array.prototype.forEach.call(clipboard.items, function (item) {
                    if (!item || item.kind !== 'file') return;
                    var file = item.getAsFile ? item.getAsFile() : null;
                    if (file) files.push(file);
                });
            }
            if (!files.length && clipboard.files) files = Array.prototype.slice.call(clipboard.files);
            if (!files.length) return;
            event.preventDefault();
            addFiles(files);
        });
        commentForm.addEventListener('submit', async function (e) {
            e.preventDefault();
            var text = document.getElementById('commentText').value.trim();
            if (!text && !pendingImages.length) return;
            var fd = new FormData();
            fd.append('content', text);
            pendingImages.forEach(function (item, index) {
                var name = item.file && item.file.name ? item.file.name : ('pasted-image-' + (index + 1) + '.png');
                fd.append('images', item.file, name);
            });
            var submit = commentForm.querySelector('button[type="submit"]');
            if (submit) submit.disabled = true;
            try {
                var res = await fetch('/api/comments/' + encodeURIComponent(FILENAME), { method: 'POST', body: fd });
                var data = await res.json().catch(function () { return {}; });
                if (!res.ok) {
                    showPendingError(data.error || T('comments.post_failed'));
                    return;
                }
                // Keep the composer open for the next comment. Disabling the
                // submit button moved focus to <body>; putting it back in the
                // empty textarea stops the writing tools from collapsing (and
                // the list from shifting) while the new comment is fetched.
                focusMainComment();
                commentForm.reset();
                clearPendingImages();
                clearPendingError();
                await refreshComments({ preserveDraft: true });
            } catch (err) {
                showPendingError(T('comments.network_retry'));
            } finally {
                if (submit) submit.disabled = false;
            }
        });
    }

    commentList.addEventListener('click', function (event) {
        var imageButton = event.target.closest ? event.target.closest('.comment-image-btn') : null;
        if (imageButton && commentList.contains(imageButton)) {
            openCommentGallery(imageButton);
            return;
        }
        var button = event.target.closest ? event.target.closest('[data-comment-action]') : null;
        if (!button || !commentList.contains(button)) return;
        var action = button.dataset.commentAction;
        var id = Number(button.dataset.id);
        if (action === 'like') reactToComment(id, 'like');
        else if (action === 'dislike') reactToComment(id, 'dislike');
        else if (action === 'reply') startReply(id);
        else if (action === 'more') openCommentMenu(id, button);
    });

    document.addEventListener('auth:login', function (event) {
        if (!event.detail || !event.detail.user) return;
        if (commentForm) commentForm.hidden = false;
        if (commentLoginHint) commentLoginHint.hidden = true;
        refreshComments();
        scheduleCommentDockUpdate();
    });

    try {
        var initial = JSON.parse(document.getElementById('commentsData').textContent || '[]');
        setComments(initial);
        updateCommentCount(0);
    } catch (err) {
        commentCount = Number(section.dataset.count) || 0;
    }
    applyCommentFilters();

    /* Comments refresh about every three minutes, silently when SSE reports a
       new comment or reply, and on demand from the composer's refresh button.
       Every rebuild keeps the reader's current comment in view. Polling pauses
       while the tab is hidden and catches up on return; unchanged responses
       leave the DOM (and any open reply draft) untouched. */
    function scheduleSilentCommentRefresh(delay) {
        if (document.hidden) return;
        if (commentSilentTimer) window.clearTimeout(commentSilentTimer);
        commentSilentTimer = window.setTimeout(function () {
            commentSilentTimer = 0;
            if (commentRefreshBusy) {
                scheduleSilentCommentRefresh(250);
                return;
            }
            refreshComments({ preserveDraft: true });
        }, typeof delay === 'number' ? delay : 220);
    }
    function scheduleCommentPoll() {
        if (commentPollTimer) {
            window.clearTimeout(commentPollTimer);
            commentPollTimer = 0;
        }
        if (document.hidden) return;
        commentPollTimer = window.setTimeout(async function () {
            commentPollTimer = 0;
            if (commentRefreshBusy) {
                scheduleCommentPoll();
                return;
            }
            await refreshComments({ preserveDraft: true });
            scheduleCommentPoll();
        }, COMMENTS_POLL_MS);
    }
    async function refreshCommentsNow() {
        if (!refreshBtn || commentRefreshBusy) {
            focusBeforeAction = '';
            return;
        }
        commentRefreshBusy = true;
        // Keep the writing tools expanded while the button is disabled and
        // focus briefly falls to <body>, so the manual refresh never collapses
        // the composer under the reader.
        commentRefreshKeepOpen = true;
        if (commentPollTimer) {
            window.clearTimeout(commentPollTimer);
            commentPollTimer = 0;
        }
        var refreshButtons = [refreshBtn];
        refreshButtons.forEach(function (button) {
            if (!button) return;
            button.disabled = true;
            button.classList.add('is-busy');
            button.setAttribute('aria-busy', 'true');
        });
        var restoreFocus = focusBeforeAction;
        focusBeforeAction = '';
        // Keyboard activation does not fire pointerdown, and a mouse click on
        // an unfocused button only focuses it after pointerdown. In both cases
        // the trigger is the active element by the time the click runs, so
        // recover it here before disabling the buttons moves focus to <body>.
        if (!restoreFocus) {
            var trigger = document.activeElement;
            if (trigger === refreshBtn) restoreFocus = 'refresh';
            else if (trigger && trigger.id === 'commentText') restoreFocus = 'main';
        }
        var ok = false;
        try {
            ok = await refreshComments({ preserveDraft: true, restoreFocus: restoreFocus });
        } finally {
            refreshButtons.forEach(function (button) {
                if (!button) return;
                button.disabled = false;
                button.classList.remove('is-busy');
                button.removeAttribute('aria-busy');
            });
            commentRefreshBusy = false;
            commentRefreshKeepOpen = false;
        }
        if (ok && restoreFocus === 'refresh') {
            // The buttons were disabled while the request was in flight, so
            // focus can only be restored once they are enabled again.
            refreshBtn.focus({ preventScroll: true });
        }
        syncComposerState();
        showCommentFlash(ok ? T('comments.refreshed') : T('comments.refresh_failed'), !ok);
        scheduleCommentPoll();
    }
    function commentDockMetrics() {
        if (!commentForm || !commentComposer || !commentDockActive) return null;
        var formRect = commentForm.getBoundingClientRect();
        if (formRect.width <= 0 || formRect.height <= 0) return null;
        commentList.style.paddingBottom = Math.max(0, Math.ceil(formRect.height + 22)) + 'px';
        return { active: true, height: Math.ceil(formRect.height), left: formRect.left, right: formRect.right };
    }
    function dispatchCommentDock(detail) {
        try {
            window.dispatchEvent(new CustomEvent('comments:dock', { detail: detail }));
        } catch (err) {}
    }
    function syncCommentDockMetrics() {
        if (!commentDockActive) return;
        var metrics = commentDockMetrics();
        if (!metrics) return;
        var key = [metrics.height, metrics.left, metrics.right].join('|');
        if (key === commentDockLastKey) return;
        commentDockLastKey = key;
        dispatchCommentDock(metrics);
    }
    function setCommentDock(active) {
        if (!commentForm || !commentComposer) return;
        if (active === commentDockActive) {
            if (active) syncCommentDockMetrics();
            return;
        }
        if (active) {
            var rect = commentComposer.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) return;
            commentComposer.style.minHeight = Math.ceil(rect.height) + 'px';
            commentForm.style.setProperty('--comment-dock-left', Math.round(rect.left) + 'px');
            commentForm.style.setProperty('--comment-dock-width', Math.round(rect.width) + 'px');
            commentDockActive = true;
            commentForm.classList.add('is-docked');
            syncCommentDockMetrics();
        } else {
            commentDockActive = false;
            commentDockLastKey = '';
            commentForm.classList.remove('is-docked');
            commentForm.style.removeProperty('--comment-dock-left');
            commentForm.style.removeProperty('--comment-dock-width');
            commentComposer.style.minHeight = '';
            commentList.style.paddingBottom = '';
            dispatchCommentDock({ active: false, height: 0, left: 0, right: 0 });
        }
    }
    function updateCommentDock() {
        if (!commentForm || !commentComposer) return;
        if (commentForm.hidden) {
            setCommentDock(false);
            return;
        }
        var composerRect = commentComposer.getBoundingClientRect();
        var sectionRect = section.getBoundingClientRect();
        var shouldDock = composerRect.width > 0 && composerRect.bottom <= 0 && sectionRect.bottom > 16;
        if (shouldDock !== commentDockActive) {
            setCommentDock(shouldDock);
            return;
        }
        if (commentDockActive) {
            commentForm.style.setProperty('--comment-dock-left', Math.round(composerRect.left) + 'px');
            commentForm.style.setProperty('--comment-dock-width', Math.round(composerRect.width) + 'px');
            syncCommentDockMetrics();
        }
    }
    function scheduleCommentDockUpdate() {
        if (commentDockScheduled) return;
        commentDockScheduled = true;
        window.requestAnimationFrame(function () {
            commentDockScheduled = false;
            updateCommentDock();
        });
    }
    window.addEventListener('scroll', scheduleCommentDockUpdate, { passive: true });
    window.addEventListener('resize', scheduleCommentDockUpdate);
    window.addEventListener('orientationchange', scheduleCommentDockUpdate);
    function rememberFocusBeforeAction() {
        var active = document.activeElement;
        if (active && active.id === 'commentText') {
            focusBeforeAction = 'main';
        } else if (active && active === refreshBtn) {
            focusBeforeAction = 'refresh';
        } else if (active && openReplyForm && openReplyForm.contains(active)) {
            focusBeforeAction = 'reply';
        } else {
            focusBeforeAction = '';
        }
    }
    if (refreshBtn) refreshBtn.addEventListener('pointerdown', rememberFocusBeforeAction);
    if (refreshBtn) refreshBtn.addEventListener('click', refreshCommentsNow);
    document.addEventListener('realtime:comment-new', function () {
        scheduleSilentCommentRefresh(220);
    });
    document.addEventListener('realtime:sync', function (event) {
        var reason = event.detail && event.detail.reason;
        if (reason === 'reconnect' || reason === 'restore') scheduleSilentCommentRefresh(220);
    });
    document.addEventListener('visibilitychange', function () {
        if (document.hidden) {
            if (commentPollTimer) {
                window.clearTimeout(commentPollTimer);
                commentPollTimer = 0;
            }
            if (commentSilentTimer) {
                window.clearTimeout(commentSilentTimer);
                commentSilentTimer = 0;
            }
            return;
        }
        scheduleSilentCommentRefresh(0);
        scheduleCommentPoll();
    });
    scheduleCommentPoll();
    scheduleCommentDockUpdate();
})();
