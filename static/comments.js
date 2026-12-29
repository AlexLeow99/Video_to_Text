(function () {
    'use strict';

    var section = document.getElementById('commentsSection');
    var commentForm = document.getElementById('commentForm');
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
    var commentRefreshSeq = 0;
    var commentsSignature = '';
    var refreshBtn = document.getElementById('commentRefreshBtn');
    var commentNewNote = document.getElementById('commentNewNote');
    var commentsEtag = section.dataset.commentEtag || '';
    var commentHintSeq = 0;
    var focusBeforeAction = '';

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
    function showNewCommentHint() {
        commentHintSeq++;
        if (commentNewNote) commentNewNote.hidden = false;
    }
    function hideNewCommentHint() {
        if (commentNewNote) commentNewNote.hidden = true;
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
        if (c.reply_to) main.appendChild(el('p', 'comment-reply-to', TF('comments.reply_to', { name: c.reply_to })));
        if (c.content) main.appendChild(el('p', 'comment-content', c.content));
        if (c.image) {
            var img = el('img', 'comment-img');
            img.src = '/static/' + c.image;
            img.alt = 'comment image';
            img.loading = 'lazy';
            img.addEventListener('click', function () { if (window.openLightbox) window.openLightbox(img.src); });
            main.appendChild(img);
        }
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

    async function refreshComments(options) {
        options = options || {};
        var seq = ++commentRefreshSeq;
        var hintSeq = commentHintSeq;
        try {
            var headers = { 'Accept': 'application/json' };
            if (commentsEtag) headers['If-None-Match'] = commentsEtag;
            var res = await fetch('/api/comments/' + encodeURIComponent(FILENAME), {
                headers: headers,
                cache: 'no-store'
            });
            if (seq !== commentRefreshSeq) return false;
            if (res.status === 304) {
                if (commentHintSeq === hintSeq) hideNewCommentHint();
                restoreCommentFocus(options.restoreFocus);
                return true;
            }
            if (!res.ok) return false;
            var nextEtag = res.headers.get('ETag') || '';
            var rows = await res.json();
            if (seq !== commentRefreshSeq) return false;
            if (!Array.isArray(rows)) return false;
            if (nextEtag) commentsEtag = nextEtag;
            if (commentHintSeq === hintSeq) hideNewCommentHint();
            if (JSON.stringify(rows) === commentsSignature) {
                restoreCommentFocus(options.restoreFocus);
                return true;
            }
            var draft = options.preserveDraft ? captureReplyDraft() : null;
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
        form.appendChild(el('p', 'reply-form-label', TF('comments.reply_to', { name: c.username })));
        var textarea = el('textarea');
        textarea.maxLength = 500;
        textarea.placeholder = T('comments.reply_placeholder');
        textarea.setAttribute('aria-label', TF('comments.reply_to', { name: c.username }));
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
            await refreshComments();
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
            await refreshComments();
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
        var preview = document.getElementById('commentPreview');
        var fileName = document.getElementById('commentFileName');
        if (imageInput) {
            imageInput.addEventListener('change', function () {
                var file = imageInput.files[0];
                if (!file) { preview.hidden = true; fileName.textContent = ''; return; }
                if (file.size > 8 * 1024 * 1024) {
                    alert(T('comments.image_too_large'));
                    imageInput.value = '';
                    return;
                }
                preview.src = URL.createObjectURL(file);
                preview.hidden = false;
                fileName.textContent = file.name;
            });
        }
        commentForm.addEventListener('submit', async function (e) {
            e.preventDefault();
            var text = document.getElementById('commentText').value.trim();
            var file = imageInput ? imageInput.files[0] : null;
            if (!text && !file) return;
            var fd = new FormData();
            fd.append('content', text);
            if (file) fd.append('image', file);
            var submit = commentForm.querySelector('button[type="submit"]');
            if (submit) submit.disabled = true;
            try {
                var res = await fetch('/api/comments/' + encodeURIComponent(FILENAME), { method: 'POST', body: fd });
                var data = await res.json().catch(function () { return {}; });
                if (!res.ok) { alert(data.error || T('comments.post_failed')); return; }
                commentForm.reset();
                if (preview) preview.hidden = true;
                if (fileName) fileName.textContent = '';
                await refreshComments();
            } catch (err) {
                alert(T('comments.network_retry'));
            } finally {
                if (submit) submit.disabled = false;
            }
        });
    }

    commentList.addEventListener('click', function (event) {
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
    });

    try {
        var initial = JSON.parse(document.getElementById('commentsData').textContent || '[]');
        setComments(initial);
        updateCommentCount(0);
    } catch (err) {
        commentCount = Number(section.dataset.count) || 0;
    }
    applyCommentFilters();

    /* Comments refresh about every three minutes, plus an explicit refresh
       button. Polling pauses while the tab is hidden and catches up on return;
       unchanged responses leave the DOM (and any open reply draft) untouched. */
    function scheduleCommentPoll() {
        if (commentPollTimer) {
            window.clearTimeout(commentPollTimer);
            commentPollTimer = 0;
        }
        if (document.hidden) return;
        commentPollTimer = window.setTimeout(async function () {
            commentPollTimer = 0;
            await refreshComments({ preserveDraft: true });
            scheduleCommentPoll();
        }, COMMENTS_POLL_MS);
    }
    async function refreshCommentsNow() {
        if (!refreshBtn || refreshBtn.disabled) {
            focusBeforeAction = '';
            return;
        }
        if (commentPollTimer) {
            window.clearTimeout(commentPollTimer);
            commentPollTimer = 0;
        }
        refreshBtn.disabled = true;
        refreshBtn.classList.add('is-busy');
        refreshBtn.setAttribute('aria-busy', 'true');
        var restoreFocus = focusBeforeAction;
        focusBeforeAction = '';
        var ok = false;
        try {
            ok = await refreshComments({ preserveDraft: true, restoreFocus: restoreFocus });
        } finally {
            refreshBtn.disabled = false;
            refreshBtn.classList.remove('is-busy');
            refreshBtn.removeAttribute('aria-busy');
        }
        showCommentFlash(ok ? T('comments.refreshed') : T('comments.refresh_failed'), !ok);
        scheduleCommentPoll();
    }
    function rememberFocusBeforeAction() {
        var active = document.activeElement;
        if (active && active.id === 'commentText') {
            focusBeforeAction = 'main';
        } else if (active && openReplyForm && openReplyForm.contains(active)) {
            focusBeforeAction = 'reply';
        } else {
            focusBeforeAction = '';
        }
    }
    if (refreshBtn) refreshBtn.addEventListener('pointerdown', rememberFocusBeforeAction);
    if (commentNewNote) commentNewNote.addEventListener('pointerdown', rememberFocusBeforeAction);
    if (refreshBtn) refreshBtn.addEventListener('click', refreshCommentsNow);
    if (commentNewNote) commentNewNote.addEventListener('click', refreshCommentsNow);
    document.addEventListener('realtime:comment-new', function (event) {
        var message = event.detail || {};
        if (message.username && CURRENT_USER && String(message.username) === String(CURRENT_USER)) return;
        showNewCommentHint();
    });
    document.addEventListener('visibilitychange', function () {
        if (document.hidden) {
            if (commentPollTimer) {
                window.clearTimeout(commentPollTimer);
                commentPollTimer = 0;
            }
            return;
        }
        refreshComments({ preserveDraft: true });
        scheduleCommentPoll();
    });
    scheduleCommentPoll();
})();
