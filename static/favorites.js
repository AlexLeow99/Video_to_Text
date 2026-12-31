/* Account favorites + favorites folders.
   A video can belong to several folders at once while the favorite itself
   (and its public count) stays one per user. Shared by the favorites page
   (folder tabs, folder manager, per-card folder trigger and remove button)
   and the player action bar (multi-select folder picker). The initial state
   is server-rendered; this script keeps every favorite button, count and
   folder widget in sync with local mutations and resynchronizes from
   /api/favorites after an in-place login or a bfcache restore. */
(function () {
    'use strict';

    var MAX_FOLDERS = 20;
    var MAX_FOLDER_NAME = 30;

    /* ------------------------------------------------------------ state */

    var favoriteSet = new Set();   // filenames favorited by the signed-in user
    var folderMap = {};            // filename -> array of folder ids (membership)
    var folders = [];              // [{ id, name, isDefault }] in display order
    var defaultFolderID = 0;
    var busy = new Set();          // filenames with a favorite request in flight
    var refreshInFlight = null;
    var stateEpoch = 0;            // bumped by local mutations; stale refreshes are ignored

    var activeFolderTab = 'all';   // 'all' or a folder id as a string
    var creatingFolder = false;
    var renamingFolderID = 0;
    var deletingFolderID = 0;
    var deleteConfirmID = 0;
    var createLimitShown = false;
    var editingFolderID = 0;       // custom folder row currently in inline rename mode
    var reorderingFolders = false;
    var dragState = null;

    var popoverEl = null;
    var pickerTrigger = null;
    var pickerFilename = '';
    var pickerDraft = [];           // pending folder membership while open; applied only on Done
    var pickerCreating = false;
    var pickerOpenedAt = 0;        // ignore scroll events queued right before opening

    /* Inline SVG icons for the folder manager and the picker's inline create
       controls. Strings contain markup only; labels always come from i18n. */
    var ICON = {
        folder: '<svg class="ui-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M3.5 7.5A2.5 2.5 0 0 1 6 5h3.2l1.8 2H18a2.5 2.5 0 0 1 2.5 2.5v7A2.5 2.5 0 0 1 18 19H6a2.5 2.5 0 0 1-2.5-2.5v-9Z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/></svg>',
        grip: '<svg class="ui-icon" viewBox="0 0 24 24" aria-hidden="true"><circle cx="9" cy="6.5" r="1.35" fill="currentColor"/><circle cx="15" cy="6.5" r="1.35" fill="currentColor"/><circle cx="9" cy="12" r="1.35" fill="currentColor"/><circle cx="15" cy="12" r="1.35" fill="currentColor"/><circle cx="9" cy="17.5" r="1.35" fill="currentColor"/><circle cx="15" cy="17.5" r="1.35" fill="currentColor"/></svg>',
        lock: '<svg class="ui-icon" viewBox="0 0 24 24" aria-hidden="true"><rect x="6" y="10.5" width="12" height="8.5" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>',
        pencil: '<svg class="ui-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 20h4L18.5 9.5a2.1 2.1 0 0 0-3-3L5 17v3Z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><path d="m14.5 6.5 3 3" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>',
        trash: '<svg class="ui-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M9.5 7V5h5v2m-8 0 1 12h7l1-12M10 11v5m4-5v5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>',
        check: '<svg class="ui-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12.5 4.2 4.2L19 6.8" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
        close: '<svg class="ui-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/></svg>',
        plus: '<svg class="ui-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>'
    };

    /* ------------------------------------------------------------ helpers */

    function txt(key, fallback) {
        return window.T ? window.T(key, fallback) : (fallback || key);
    }
    function fmt(key, params, fallback) {
        if (window.TF) return window.TF(key, params, fallback);
        var text = txt(key, fallback);
        if (params) {
            Object.keys(params).forEach(function (name) {
                text = text.split('{' + name + '}').join(params[name]);
            });
        }
        return text;
    }
    function toast(message, isError) {
        if (message && window.showAppToast) window.showAppToast(message, !!isError);
    }
    function warn() {
        if (window.console && console.warn) console.warn.apply(console, arguments);
    }
    function isLoggedIn() {
        return !!(window.CURRENT_USER && String(window.CURRENT_USER).trim());
    }
    function toArray(list) {
        return Array.prototype.slice.call(list || []);
    }
    function byId(id) {
        return document.getElementById(id);
    }
    function trimString(value) {
        return String(value == null ? '' : value).replace(/^\s+|\s+$/g, '');
    }
    function runeLength(value) {
        var count = 0;
        var text = String(value == null ? '' : value);
        for (var i = 0; i < text.length; i++) {
            var code = text.charCodeAt(i);
            if (code >= 0xD800 && code <= 0xDBFF && i + 1 < text.length) {
                var next = text.charCodeAt(i + 1);
                if (next >= 0xDC00 && next <= 0xDFFF) i++;
            }
            count++;
        }
        return count;
    }
    function focusEl(el, preventScroll) {
        if (!el || !document.contains(el)) return;
        try {
            if (preventScroll) el.focus({ preventScroll: true });
            else el.focus();
        } catch (err) {
            try { el.focus(); } catch (err2) { /* element is not focusable */ }
        }
    }
    function hasClass(el, name) {
        return !!(el && el.classList && el.classList.contains(name));
    }
    function hasOwn(obj, key) {
        return Object.prototype.hasOwnProperty.call(obj, key);
    }
    function hasFavoritesPage() {
        return !!byId('favoritesPage');
    }
    function allCards() {
        return toArray(document.querySelectorAll('[data-favorite-card]'));
    }
    function allFavoriteButtons() {
        return toArray(document.querySelectorAll('[data-favorite-filename]'));
    }
    function allCardTriggers() {
        return toArray(document.querySelectorAll('[data-favorite-folder-trigger]'));
    }

    /* ------------------------------------------------------------ folder state */

    function normalizeFolders(list) {
        var out = [];
        var seen = {};
        (list || []).forEach(function (item) {
            if (!item || typeof item !== 'object') return;
            var id = Number(item.id);
            if (!isFinite(id) || id < 0 || hasOwn(seen, String(id))) return;
            seen[String(id)] = true;
            out.push({
                id: id,
                name: item.name == null ? '' : String(item.name),
                isDefault: !!item.is_default
            });
        });
        return out;
    }

    function folderExistsIn(list, id) {
        id = Number(id);
        for (var i = 0; i < list.length; i++) {
            if (list[i].id === id) return true;
        }
        return false;
    }
    function folderByIDIn(list, id) {
        id = Number(id);
        for (var i = 0; i < list.length; i++) {
            if (list[i].id === id) return list[i];
        }
        return null;
    }
    function folderExists(id) {
        return folderExistsIn(folders, id);
    }
    function folderByID(id) {
        return folderByIDIn(folders, id);
    }
    function folderNameByID(id) {
        var folder = folderByID(id);
        return folder ? folder.name : '';
    }
    function resolveDefaultID(list, preferred) {
        var wanted = Number(preferred);
        if (wanted > 0 && folderExistsIn(list, wanted)) return wanted;
        for (var i = 0; i < list.length; i++) {
            if (list[i].isDefault) return list[i].id;
        }
        return list.length ? list[0].id : 0;
    }
    function foldersSignature() {
        return folders.map(function (folder) {
            return folder.id + ':' + (folder.isDefault ? '1' : '0') + ':' + folder.name;
        }).join('\u0001');
    }
    /* Folder ids arrive either as JSON arrays (folder_assignments) or as the
       legacy single folder_id / comma-separated data attribute. */
    function normalizeIDList(value) {
        var out = [];
        var seen = {};
        var list;
        if (Array.isArray(value)) list = value;
        else if (typeof value === 'string') list = value.split(',');
        else if (value == null || value === '') list = [];
        else list = [value];
        list.forEach(function (raw) {
            var id = Number(trimString(raw));
            if (!(id > 0) || !isFinite(id) || hasOwn(seen, String(id))) return;
            seen[String(id)] = true;
            out.push(id);
        });
        return out;
    }
    function sortFolderIDsByDisplay(ids) {
        var out = [];
        folders.forEach(function (folder) {
            if (ids.indexOf(folder.id) >= 0) out.push(folder.id);
        });
        return out;
    }
    /* Keep only ids that exist in list (defaulting to folders) and order them
       the way the folders are displayed. A favorited video with no valid
       membership falls back to the default folder, mirroring the server. */
    function cleanFolderIDs(ids, list, fallbackID) {
        var source = list || folders;
        var valid = [];
        (ids || []).forEach(function (raw) {
            var id = Number(raw);
            if (id > 0 && folderExistsIn(source, id) && valid.indexOf(id) < 0) valid.push(id);
        });
        if (!valid.length && fallbackID > 0 && folderExistsIn(source, fallbackID)) valid.push(fallbackID);
        var ordered = [];
        source.forEach(function (folder) {
            if (valid.indexOf(folder.id) >= 0) ordered.push(folder.id);
        });
        return ordered;
    }
    /* Favorites always belong to at least one folder that still exists;
       anything stale (deleted folder, unassigned legacy row) falls back to
       the default folder. Non-favorites carry no membership. */
    function normalizeFolderAssignments() {
        var def = folderExists(defaultFolderID) ? defaultFolderID : 0;
        favoriteSet.forEach(function (filename) {
            folderMap[filename] = cleanFolderIDs(normalizeIDList(folderMap[filename]), folders, def);
        });
        Object.keys(folderMap).forEach(function (filename) {
            if (!favoriteSet.has(filename)) delete folderMap[filename];
        });
    }
    function favoriteFoldersFor(filename) {
        if (!favoriteSet.has(filename)) return [];
        var ids = normalizeIDList(folderMap[filename]);
        if (!ids.length) ids = cleanFolderIDs([], folders, folderExists(defaultFolderID) ? defaultFolderID : 0);
        else ids = sortFolderIDsByDisplay(ids);
        return ids;
    }
    function favoriteFolderFor(filename) {
        var ids = favoriteFoldersFor(filename);
        return ids.length ? ids[0] : 0;
    }
    function folderCounts() {
        var counts = {};
        folders.forEach(function (folder) { counts[folder.id] = 0; });
        favoriteSet.forEach(function (filename) {
            favoriteFoldersFor(filename).forEach(function (id) {
                counts[id] = (counts[id] || 0) + 1;
            });
        });
        return counts;
    }
    /* Apply a folders payload (folder CRUD, reorder, picker creation) and, when
       the response carries folder memberships, refresh every favorite's
       membership too (deleting a folder moves its videos to the default one). */
    function setFoldersFromPayload(payload) {
        if (!payload || !Array.isArray(payload.folders)) return false;
        var list = normalizeFolders(payload.folders);
        folders = list;
        defaultFolderID = resolveDefaultID(list, payload.default_id);
        var def = folderExists(defaultFolderID) ? defaultFolderID : 0;
        var primary = payload.assignments && typeof payload.assignments === 'object' ? payload.assignments : null;
        var matrix = payload.folder_assignments && typeof payload.folder_assignments === 'object' ? payload.folder_assignments : null;
        if (matrix || primary) {
            favoriteSet.forEach(function (filename) {
                var ids = null;
                if (matrix && hasOwn(matrix, filename)) ids = normalizeIDList(matrix[filename]);
                else if (primary && primary[filename] != null) ids = normalizeIDList([primary[filename]]);
                else ids = normalizeIDList(folderMap[filename]);
                folderMap[filename] = cleanFolderIDs(ids, list, def);
            });
        }
        normalizeFolderAssignments();
        updateFoldersDataScript();
        return true;
    }
    function updateFoldersDataScript() {
        var el = byId('favoriteFoldersData');
        if (!el) return;
        try {
            el.textContent = JSON.stringify(folders.map(function (folder) {
                return { id: folder.id, name: folder.name, is_default: !!folder.isDefault };
            }));
        } catch (err) { /* read-only or detached; state lives in memory anyway */ }
    }
    function foldersFromDom() {
        var list = [];
        var seen = {};
        toArray(document.querySelectorAll('#favoriteFolderTabs .folder-tab[data-folder-tab]')).forEach(function (tab) {
            var key = tab.getAttribute('data-folder-tab');
            if (!key || key === 'all') return;
            var id = Number(key);
            if (!(id > 0) || hasOwn(seen, String(id))) return;
            seen[String(id)] = true;
            var nameEl = tab.querySelector('.folder-tab-name');
            var name = nameEl ? trimString(nameEl.textContent) : trimString(tab.textContent);
            list.push({ id: id, name: name, isDefault: !!tab.querySelector('.folder-default-badge') });
        });
        if (list.length) {
            var hasDefault = false;
            list.forEach(function (folder) { if (folder.isDefault) hasDefault = true; });
            if (!hasDefault) list[0].isDefault = true;
        }
        return list;
    }
    function readFoldersFromPage() {
        var parsed = false;
        var el = byId('favoriteFoldersData');
        if (el) {
            try {
                var raw = JSON.parse(el.textContent || '[]');
                if (Array.isArray(raw)) {
                    parsed = true;
                    folders = normalizeFolders(raw);
                }
            } catch (err) {
                warn('favorites: invalid #favoriteFoldersData', err);
            }
        }
        if (!parsed || (!folders.length && hasFavoritesPage())) {
            var fallback = foldersFromDom();
            if (fallback.length) folders = fallback;
        }
        defaultFolderID = resolveDefaultID(folders, 0);
    }
    function seedFavoritesFromDom() {
        favoriteSet = new Set();
        folderMap = {};
        var fallbackFolder = folderExists(defaultFolderID) ? defaultFolderID : 0;
        function seed(filename, ids) {
            if (!filename) return;
            favoriteSet.add(filename);
            if (hasOwn(folderMap, filename)) return;
            folderMap[filename] = cleanFolderIDs(ids, folders, fallbackFolder);
        }
        function membershipFrom(el) {
            var raw = el.getAttribute('data-favorite-folders');
            if (raw != null && trimString(raw) !== '') return normalizeIDList(raw);
            return normalizeIDList(el.getAttribute('data-favorite-folder'));
        }
        allCards().forEach(function (card) {
            var filename = card.getAttribute('data-favorite-card');
            if (!filename) return;
            seed(filename, membershipFrom(card));
        });
        allFavoriteButtons().forEach(function (btn) {
            var filename = btn.getAttribute('data-favorite-filename');
            if (!filename) return;
            var active = btn.getAttribute('aria-pressed') === 'true' || hasClass(btn, 'is-favorited');
            if (!active) return;
            seed(filename, membershipFrom(btn));
        });
        normalizeFolderAssignments();
    }
    function whenRefreshIdle() {
        if (!refreshInFlight) return Promise.resolve();
        return refreshInFlight.then(function () {}, function () {});
    }
    function postJSON(url, body) {
        return fetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'Accept': 'application/json' },
            credentials: 'same-origin',
            body: JSON.stringify(body || {})
        }).then(function (res) {
            return res.json().catch(function () { return {}; }).then(function (data) {
                return {
                    ok: !!res.ok,
                    status: res.status,
                    data: (data && typeof data === 'object') ? data : {}
                };
            });
        });
    }

    /* ------------------------------------------------------------ buttons + counts */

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
        var aria = title ? fmt('library.toggle_aria', { action: action, title: title }, action + ': ' + title) : action;
        btn.setAttribute('aria-label', aria);
        if (!label) btn.setAttribute('title', aria);

        if (btn.getAttribute('data-favorite-picker') === 'true') {
            var open = !!(popoverEl && pickerTrigger === btn);
            var ids = active ? favoriteFoldersFor(filename) : [];
            btn.setAttribute('aria-expanded', open ? 'true' : 'false');
            btn.setAttribute('data-favorite-folder', String(ids.length ? ids[0] : 0));
            btn.setAttribute('data-favorite-folders', ids.join(','));
            btn.classList.toggle('is-picker-open', open);
        }
    }
    function isCardTrigger(el) {
        return !!(el && el.getAttribute && el.getAttribute('data-favorite-folder-trigger') != null);
    }
    function triggerIsOpen(btn) {
        return !!(popoverEl && pickerTrigger === btn);
    }
    function folderListText(ids) {
        var names = [];
        (ids || []).forEach(function (id) {
            var name = folderNameByID(id);
            if (name) names.push(name);
        });
        return names.join(txt('library.folder_list_separator', ', '));
    }
    /* Per-card folder trigger on the favorites page: the visible text lists
       every folder the video belongs to; the same popover as the player's
       favorite button edits that membership. */
    function paintCardTriggers() {
        allCardTriggers().forEach(function (btn) {
            var filename = btn.getAttribute('data-favorite-folder-trigger');
            if (!filename) return;
            var ids = favoriteSet.has(filename) ? favoriteFoldersFor(filename) : [];
            var text = folderListText(ids);
            var textEl = btn.querySelector('[data-favorite-folder-trigger-text]');
            if (textEl) textEl.textContent = text;
            if (text) btn.title = text;
            else btn.removeAttribute('title');
            var title = btn.getAttribute('data-favorite-folder-trigger-title') || '';
            btn.setAttribute('aria-label', title
                ? fmt('library.favorite_folders_edit_aria', { title: title }, 'Edit folders for {title}')
                : text);
            var open = triggerIsOpen(btn);
            btn.setAttribute('aria-expanded', open ? 'true' : 'false');
            btn.classList.toggle('is-picker-open', open);
            btn.setAttribute('data-favorite-folders', ids.join(','));
            btn.setAttribute('data-favorite-folder', String(ids.length ? ids[0] : 0));
        });
    }
    function paintAll() {
        allFavoriteButtons().forEach(paintButton);
        paintCardTriggers();
        paintPickerBusy();
    }
    /* Only the affected video's counters are touched; other server-rendered
       values stay untouched until that video changes. */
    function applyCount(filename, count) {
        if (filename == null || count == null) return;
        var num = Number(count);
        if (!isFinite(num)) return;
        var text = String(num);
        var aria = fmt('library.favorite_count_aria', { count: num }, 'Favorite count: ' + text);
        var people = fmt('library.favorites_people', { count: num }, 'Favorited by ' + text);
        toArray(document.querySelectorAll('[data-favorite-count-filename]')).forEach(function (el) {
            if (el.getAttribute('data-favorite-count-filename') !== filename) return;
            el.textContent = text;
            el.setAttribute('aria-label', aria);
        });
        toArray(document.querySelectorAll('[data-favorite-count-text]')).forEach(function (el) {
            if (el.getAttribute('data-favorite-count-text') !== filename) return;
            el.textContent = people;
        });
    }

    /* ------------------------------------------------------------ player folder picker */

    function paintPickerBusy() {
        if (!popoverEl) return;
        var pending = busy.has(pickerFilename);
        popoverEl.classList.toggle('is-busy', pending);
        if (pending) popoverEl.setAttribute('aria-busy', 'true');
        else popoverEl.removeAttribute('aria-busy');
        toArray(popoverEl.querySelectorAll('.favorite-folder-option')).forEach(function (item) {
            item.classList.toggle('is-busy', pending);
            if (pending) item.setAttribute('aria-disabled', 'true');
            else item.removeAttribute('aria-disabled');
        });
    }
    function pickerFolders() {
        if (folders.length) return folders.slice();
        /* Defensive fallback when no folder payload is available: the backend
           treats an omitted folder_id as "save to the default folder". */
        return [{ id: 0, name: txt('library.favorite_default_folder'), isDefault: true }];
    }
    function pickerDraftSelection() {
        return cleanFolderIDs(normalizeIDList(pickerDraft), folders, 0);
    }
    function buildPickerItem(folder, selectedIDs) {
        var item = document.createElement('button');
        item.type = 'button';
        var isCurrent = selectedIDs.indexOf(folder.id) >= 0;
        item.className = 'favorite-folder-option' + (isCurrent ? ' is-current' : '');
        item.setAttribute('role', 'menuitemcheckbox');
        item.setAttribute('aria-checked', isCurrent ? 'true' : 'false');
        item.setAttribute('tabindex', '-1');
        item.setAttribute('data-folder-choice', String(folder.id));

        var check = document.createElement('span');
        check.className = 'favorite-folder-option-check';
        check.setAttribute('aria-hidden', 'true');
        if (isCurrent) check.innerHTML = ICON.check;
        item.appendChild(check);

        var name = document.createElement('span');
        name.className = 'favorite-folder-option-name';
        name.textContent = folder.name;
        item.appendChild(name);

        if (folder.isDefault) {
            var badge = document.createElement('span');
            badge.className = 'favorite-folder-option-badge';
            badge.textContent = txt('library.default_folder_badge');
            item.appendChild(badge);
        }
        return item;
    }
    function pickerCreateOpen() {
        if (!popoverEl) return false;
        var form = popoverEl.querySelector('[data-favorite-create-form]');
        return !!(form && !form.hidden);
    }
    function setPickerCreateError(message) {
        if (!popoverEl) return;
        var error = popoverEl.querySelector('[data-favorite-create-error]');
        if (!error) return;
        error.textContent = message || '';
        error.hidden = !message;
    }
    function buildPickerCreateBlock() {
        var wrap = document.createElement('div');
        wrap.className = 'favorite-folder-create';

        var toggle = document.createElement('button');
        toggle.type = 'button';
        toggle.className = 'favorite-folder-option favorite-folder-create-toggle';
        toggle.setAttribute('role', 'menuitem');
        toggle.setAttribute('tabindex', '-1');
        toggle.setAttribute('data-favorite-create-toggle', 'true');
        var icon = document.createElement('span');
        icon.className = 'favorite-folder-option-icon';
        icon.setAttribute('aria-hidden', 'true');
        icon.innerHTML = ICON.plus;
        toggle.appendChild(icon);
        var label = document.createElement('span');
        label.className = 'favorite-folder-option-name';
        label.textContent = txt('library.folder_create');
        toggle.appendChild(label);
        wrap.appendChild(toggle);

        var form = document.createElement('form');
        form.className = 'favorite-folder-create-form';
        form.autocomplete = 'off';
        form.hidden = true;
        form.setAttribute('data-favorite-create-form', 'true');
        var input = document.createElement('input');
        input.type = 'text';
        input.maxLength = MAX_FOLDER_NAME;
        input.placeholder = txt('library.folder_create_placeholder');
        input.setAttribute('aria-label', txt('library.folder_create_placeholder'));
        input.setAttribute('data-favorite-create-input', 'true');
        form.appendChild(input);
        var submit = document.createElement('button');
        submit.type = 'submit';
        submit.className = 'favorite-folder-create-confirm';
        submit.setAttribute('data-favorite-create-submit', 'true');
        submit.setAttribute('aria-label', txt('library.folder_create'));
        submit.title = txt('library.folder_create');
        submit.innerHTML = ICON.check;
        form.appendChild(submit);
        var cancel = document.createElement('button');
        cancel.type = 'button';
        cancel.className = 'favorite-folder-create-cancel';
        cancel.setAttribute('data-favorite-create-cancel', 'true');
        cancel.setAttribute('aria-label', txt('library.folder_cancel'));
        cancel.title = txt('library.folder_cancel');
        cancel.innerHTML = ICON.close;
        form.appendChild(cancel);
        wrap.appendChild(form);

        var error = document.createElement('p');
        error.className = 'favorite-folder-create-error';
        error.setAttribute('role', 'alert');
        error.setAttribute('data-favorite-create-error', 'true');
        error.hidden = true;
        wrap.appendChild(error);
        return wrap;
    }
    function pickerDivider() {
        var divider = document.createElement('div');
        divider.className = 'favorite-folder-popover-divider';
        divider.setAttribute('role', 'separator');
        return divider;
    }
    /* The menu is rebuilt in place after every toggle or folder creation so
       the check marks, the inline create block and the remove/done rows always
       match the pending selection, while the popover stays open. The pending
       selection is only sent to the server when Done is pressed. */
    function fillPickerMenu(popover, filename) {
        while (popover.firstChild) popover.removeChild(popover.firstChild);
        var favorited = favoriteSet.has(filename);
        var selected = pickerDraftSelection();
        var list = pickerFolders();

        var heading = document.createElement('div');
        heading.className = 'favorite-folder-popover-head';
        heading.setAttribute('role', 'presentation');
        heading.textContent = txt('library.favorite_picker_label');
        popover.appendChild(heading);

        var hint = document.createElement('p');
        hint.className = 'favorite-folder-popover-hint';
        hint.textContent = txt('library.favorite_picker_hint');
        popover.appendChild(hint);

        list.forEach(function (folder) {
            popover.appendChild(buildPickerItem(folder, selected));
        });

        popover.appendChild(pickerDivider());
        popover.appendChild(buildPickerCreateBlock());

        if (favorited) {
            popover.appendChild(pickerDivider());

            var remove = document.createElement('button');
            remove.type = 'button';
            remove.className = 'favorite-folder-option favorite-folder-remove';
            remove.setAttribute('role', 'menuitem');
            remove.setAttribute('tabindex', '-1');
            remove.setAttribute('data-favorite-menu-remove', 'true');

            var icon = document.createElement('span');
            icon.className = 'favorite-folder-option-icon';
            icon.setAttribute('aria-hidden', 'true');
            icon.innerHTML = '<svg class="ui-icon fav-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="m12 3.6 2.6 5.3 5.8.8-4.2 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8-4.2-4.1 5.8-.8L12 3.6Z" fill="currentColor" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/></svg>';
            remove.appendChild(icon);

            var removeLabel = document.createElement('span');
            removeLabel.className = 'favorite-folder-option-name';
            removeLabel.textContent = txt('library.favorite_remove_menu');
            remove.appendChild(removeLabel);

            popover.appendChild(remove);
        }

        popover.appendChild(pickerDivider());
        var done = document.createElement('button');
        done.type = 'button';
        done.className = 'favorite-folder-option favorite-folder-done';
        done.setAttribute('role', 'menuitem');
        done.setAttribute('tabindex', '-1');
        done.setAttribute('data-favorite-menu-done', 'true');
        var doneIcon = document.createElement('span');
        doneIcon.className = 'favorite-folder-option-icon';
        doneIcon.setAttribute('aria-hidden', 'true');
        doneIcon.innerHTML = ICON.check;
        done.appendChild(doneIcon);
        var doneLabel = document.createElement('span');
        doneLabel.className = 'favorite-folder-option-name';
        doneLabel.textContent = txt('library.folder_done');
        done.appendChild(doneLabel);
        popover.appendChild(done);
    }
    function buildPickerMenu(filename) {
        var popover = document.createElement('div');
        popover.className = 'favorite-folder-popover';
        popover.id = 'favoriteFolderPopover';
        popover.setAttribute('role', 'menu');
        popover.setAttribute('data-favorite-popover', 'true');
        popover.setAttribute('aria-label', txt('library.favorite_picker_label'));
        popover.setAttribute('tabindex', '-1');
        fillPickerMenu(popover, filename);
        popover.addEventListener('click', handlePopoverClick);
        popover.addEventListener('submit', handlePopoverSubmit);
        return popover;
    }
    function refreshPicker(focusChoiceID) {
        if (!popoverEl || !pickerFilename) return;
        pickerOpenedAt = Date.now();
        var scrollTop = popoverEl.scrollTop;
        fillPickerMenu(popoverEl, pickerFilename);
        paintPickerBusy();
        if (pickerTrigger) positionPopover(popoverEl, pickerTrigger);
        popoverEl.scrollTop = scrollTop;
        var target = null;
        if (focusChoiceID) {
            target = popoverEl.querySelector('[data-folder-choice="' + String(focusChoiceID) + '"]');
        }
        if (!target) target = popoverEl.querySelector('.favorite-folder-option.is-current');
        if (!target) target = popoverEl.querySelector('.favorite-folder-option');
        if (target) {
            focusEl(target, true);
            if (target.scrollIntoView) {
                try { target.scrollIntoView({ block: 'nearest' }); } catch (err) { /* older browsers */ }
            }
        }
        paintCardTriggers();
    }
    /* Position the menu next to the trigger with fixed coordinates, clamped to
       the viewport. On narrow screens it spans the available width and caps its
       height against the space below/above the button (or the whole viewport),
       scrolling internally when there are many folders. */
    function positionPopover(popover, trigger) {
        if (!popover || !trigger) return;
        var vw = window.innerWidth || document.documentElement.clientWidth || 0;
        var vh = window.innerHeight || document.documentElement.clientHeight || 0;
        var margin = 8;
        var gap = 8;
        popover.style.position = 'fixed';
        popover.style.zIndex = '140';
        popover.style.margin = '0';
        popover.style.left = '0px';
        popover.style.top = '0px';
        popover.style.right = 'auto';
        popover.style.bottom = 'auto';

        var computed = window.getComputedStyle ? window.getComputedStyle(popover) : null;
        var cssMaxWidth = computed ? parseFloat(computed.maxWidth) : NaN;
        var cssMaxHeight = computed ? parseFloat(computed.maxHeight) : NaN;
        var availW = Math.max(160, vw - margin * 2);
        var narrow = vw <= 560;

        if (narrow) {
            popover.style.minWidth = '0';
            popover.style.width = availW + 'px';
        }
        if (isNaN(cssMaxWidth) || cssMaxWidth > availW) popover.style.maxWidth = availW + 'px';

        var rect = trigger.getBoundingClientRect();
        /* Natural height before our own cap (a CSS max-height still applies). */
        var naturalH = popover.offsetHeight;
        var naturalW = popover.offsetWidth;
        if (naturalW > availW) popover.style.maxWidth = availW + 'px';

        var below = vh - rect.bottom - gap - margin;
        var above = rect.top - gap - margin;
        var top;
        var maxH;
        if (below >= naturalH) {
            top = rect.bottom + gap;
            maxH = below;
        } else if (above >= naturalH) {
            top = rect.top - gap - naturalH;
            maxH = above;
        } else if (Math.max(below, above) >= 140) {
            if (below >= above) {
                top = rect.bottom + gap;
                maxH = below;
            } else {
                maxH = above;
                top = rect.top - gap - maxH;
            }
        } else {
            top = margin;
            maxH = vh - margin * 2;
        }
        if (!isNaN(cssMaxHeight)) maxH = Math.min(maxH, cssMaxHeight);
        maxH = Math.max(80, Math.floor(maxH));
        popover.style.maxHeight = maxH + 'px';
        popover.style.overflowY = 'auto';
        popover.style.overscrollBehavior = 'contain';

        var finalW = popover.offsetWidth;
        var finalH = popover.offsetHeight;
        var left;
        if (narrow) {
            left = margin;
        } else {
            left = rect.left;
            if (left + finalW > vw - margin) left = vw - margin - finalW;
            if (left < margin) left = margin;
        }
        if (top + finalH > vh - margin) top = vh - margin - finalH;
        if (top < margin) top = margin;

        popover.style.left = Math.round(left) + 'px';
        popover.style.top = Math.round(top) + 'px';
    }
    function openPicker(btn) {
        if (!btn || !document.contains(btn)) return;
        if (!isLoggedIn()) return;
        if (popoverEl) closePicker(false);
        var filename = btn.getAttribute('data-favorite-filename')
            || btn.getAttribute('data-favorite-folder-trigger') || '';
        if (!filename) return;
        pickerTrigger = btn;
        pickerFilename = filename;
        pickerDraft = favoriteSet.has(filename) ? favoriteFoldersFor(filename).slice() : [];
        pickerOpenedAt = Date.now();
        popoverEl = buildPickerMenu(filename);
        document.body.appendChild(popoverEl);
        btn.setAttribute('aria-expanded', 'true');
        btn.classList.add('is-picker-open');
        paintPickerBusy();
        positionPopover(popoverEl, btn);
        paintCardTriggers();

        var target = popoverEl.querySelector('.favorite-folder-option.is-current')
            || popoverEl.querySelector('.favorite-folder-option');
        focusEl(target || popoverEl);
    }
    function closePicker(restoreFocus) {
        if (!popoverEl && !pickerTrigger) return;
        var trigger = pickerTrigger;
        if (popoverEl && popoverEl.parentNode) popoverEl.parentNode.removeChild(popoverEl);
        popoverEl = null;
        pickerTrigger = null;
        pickerFilename = '';
        pickerDraft = [];
        pickerCreating = false;
        pickerOpenedAt = 0;
        if (trigger) {
            trigger.setAttribute('aria-expanded', 'false');
            trigger.classList.remove('is-picker-open');
            if (restoreFocus !== false && document.contains(trigger)) focusEl(trigger, true);
        }
        paintCardTriggers();
    }
    function scrollPickerInputIntoView(input) {
        if (!popoverEl || !input) return;
        var pr = popoverEl.getBoundingClientRect();
        var ir = input.getBoundingClientRect();
        if (ir.bottom > pr.bottom - 6) popoverEl.scrollTop += ir.bottom - pr.bottom + 10;
        else if (ir.top < pr.top + 6) popoverEl.scrollTop -= pr.top + 6 - ir.top;
    }
    function openPickerCreateForm() {
        if (!popoverEl || pickerCreating || busy.has(pickerFilename)) return;
        var toggle = popoverEl.querySelector('[data-favorite-create-toggle]');
        var form = popoverEl.querySelector('[data-favorite-create-form]');
        if (!form) return;
        if (folders.length >= MAX_FOLDERS) {
            setPickerCreateError(txt('library.folder_limit'));
            return;
        }
        if (toggle) toggle.hidden = true;
        form.hidden = false;
        setPickerCreateError('');
        if (pickerTrigger) positionPopover(popoverEl, pickerTrigger);
        var input = form.querySelector('[data-favorite-create-input]');
        if (input) {
            focusEl(input, true);
            try { input.select(); } catch (err) { /* older browsers */ }
            scrollPickerInputIntoView(input);
        }
    }
    function closePickerCreateForm(restoreFocus) {
        if (!popoverEl || pickerCreating) return;
        var toggle = popoverEl.querySelector('[data-favorite-create-toggle]');
        var form = popoverEl.querySelector('[data-favorite-create-form]');
        if (!form || form.hidden) return;
        form.hidden = true;
        if (toggle) toggle.hidden = false;
        setPickerCreateError('');
        if (pickerTrigger) positionPopover(popoverEl, pickerTrigger);
        if (restoreFocus && toggle) focusEl(toggle, true);
    }
    function handlePopoverSubmit(event) {
        var form = event.target && event.target.closest
            ? event.target.closest('[data-favorite-create-form]') : null;
        if (!form) return;
        event.preventDefault();
        submitPickerCreate();
    }
    /* Create a folder inline from the picker. This is a fetch-only flow: the
       page never navigates; the folder itself is created immediately and added
       to the pending selection, which Done saves for the current video. */
    function submitPickerCreate() {
        if (!popoverEl || pickerCreating || busy.has(pickerFilename)) return;
        var popover = popoverEl;
        var trigger = pickerTrigger;
        var filename = pickerFilename;
        var form = popoverEl.querySelector('[data-favorite-create-form]');
        var input = popoverEl.querySelector('[data-favorite-create-input]');
        if (!form || !input) return;
        if (!isLoggedIn()) return;
        if (folders.length >= MAX_FOLDERS) {
            setPickerCreateError(txt('library.folder_limit'));
            return;
        }
        var name = trimString(input.value);
        if (!name || runeLength(name) > MAX_FOLDER_NAME) {
            setPickerCreateError(txt('library.folder_invalid_name'));
            focusEl(input, true);
            return;
        }
        pickerCreating = true;
        form.classList.add('is-busy');
        form.setAttribute('aria-busy', 'true');
        popoverEl.classList.add('is-creating');
        setPickerCreateError('');
        toArray(form.querySelectorAll('input, button')).forEach(function (el) { el.disabled = true; });
        postJSON('/api/favorite-folders', { name: name }).then(function (result) {
            pickerCreating = false;
            if (popoverEl === popover) {
                popover.classList.remove('is-creating');
                form.classList.remove('is-busy');
                form.removeAttribute('aria-busy');
            }
            if (result.status === 401) {
                if (popoverEl === popover && pickerTrigger === trigger) closePicker(false);
                openLoginThenReopenPicker(trigger);
                return;
            }
            if (!result.ok) {
                if (popoverEl !== popover || pickerTrigger !== trigger) {
                    toast((result.data && result.data.error) || txt('library.folder_failed'), true);
                    return;
                }
                toArray(form.querySelectorAll('input, button')).forEach(function (el) { el.disabled = false; });
                setPickerCreateError((result.data && result.data.error) || txt('library.folder_failed'));
                focusEl(input, true);
                return;
            }
            var data = result.data || {};
            var created = data.folder || {};
            var applied = setFoldersFromPayload(data);
            if (!applied && created.id) {
                folders = folders.concat(normalizeFolders([created]));
                defaultFolderID = resolveDefaultID(folders, defaultFolderID);
                normalizeFolderAssignments();
                updateFoldersDataScript();
            }
            stateEpoch++;
            if (hasFavoritesPage()) renderFolders();
            if (!document.contains(trigger) || !filename) {
                toast(txt('library.folder_created'));
                return;
            }
            var newID = Number(created.id);
            if (!(newID > 0)) {
                for (var i = folders.length - 1; i >= 0; i--) {
                    if (folders[i].name === name) { newID = folders[i].id; break; }
                }
            }
            if (!newID) {
                toast(txt('library.folder_created'));
                return;
            }
            if (popoverEl !== popover || pickerTrigger !== trigger) {
                /* The picker was dismissed (or replaced by a newer one) while
                   the request was in flight: keep the new folder, but do not
                   silently change the favorite or the newer picker's draft. */
                toast(txt('library.folder_created'));
                return;
            }
            /* The folder itself is created immediately, but selecting it for
               this video is part of the pending membership: add it to the
               draft and keep the picker open until Done saves the selection. */
            var desired = pickerDraftSelection();
            if (desired.indexOf(newID) < 0) desired.push(newID);
            pickerDraft = desired;
            refreshPicker(newID);
        }).catch(function (err) {
            pickerCreating = false;
            warn('favorites: create folder from picker failed', err);
            if (popoverEl !== popover || pickerTrigger !== trigger) {
                toast(txt('library.folder_failed'), true);
                return;
            }
            popoverEl.classList.remove('is-creating');
            form.classList.remove('is-busy');
            form.removeAttribute('aria-busy');
            toArray(form.querySelectorAll('input, button')).forEach(function (el) { el.disabled = false; });
            setPickerCreateError(txt('library.folder_failed'));
            focusEl(input, true);
        });
    }
    function shouldRestoreFocusOnOutsideClick() {
        var active = document.activeElement;
        if (!active || active === document.body || active === document.documentElement) return true;
        if (popoverEl && popoverEl.contains(active)) return true;
        /* The user clicked another focusable control; let that control keep focus. */
        return false;
    }
    function openFavoriteLogin(trigger, afterLogin) {
        var message = txt('library.favorite_login');
        if (typeof window.openLoginModal !== 'function') {
            window.alert(message);
            return;
        }
        window.openLoginModal({
            message: message,
            trigger: trigger || document.activeElement || null,
            onSuccess: function () {
                refreshFromServer().then(function () {
                    if (typeof afterLogin === 'function') afterLogin();
                });
            }
        });
    }
    function openPickerAfterLogin(btn) {
        if (popoverEl) closePicker(false);
        openFavoriteLogin(btn, function () {
            if (document.contains(btn)) openPicker(btn);
        });
    }
    function handlePopoverClick(event) {
        var target = event.target;
        if (!target || !target.closest) return;
        /* Clicks inside the popover are never outside clicks. Toggling a
           folder rebuilds the menu synchronously, which detaches the clicked
           row before the event reaches document; stop it here so the
           outside-click handler cannot mistake the stale target for a click
           outside the picker and close it. */
        event.stopPropagation();
        var createToggle = target.closest('[data-favorite-create-toggle]');
        if (createToggle) {
            event.preventDefault();
            openPickerCreateForm();
            return;
        }
        var createCancel = target.closest('[data-favorite-create-cancel]');
        if (createCancel) {
            event.preventDefault();
            closePickerCreateForm(true);
            return;
        }
        var removeBtn = target.closest('[data-favorite-menu-remove]');
        if (removeBtn) {
            event.preventDefault();
            removeFromPicker();
            return;
        }
        var doneBtn = target.closest('[data-favorite-menu-done]');
        if (doneBtn) {
            event.preventDefault();
            applyPickerDone();
            return;
        }
        var choiceBtn = target.closest('[data-folder-choice]');
        if (choiceBtn) {
            event.preventDefault();
            togglePickerFolder(Number(choiceBtn.getAttribute('data-folder-choice')));
        }
    }
    /* Toggle one folder in the pending selection only. The popover stays open
       so several folders can be picked in a row; nothing is sent to the
       server, and the favorite state, cards and counts stay as saved until
       Done applies the whole selection. Unchecking every folder is allowed:
       pressing Done with an empty selection unfavorites the video. */
    function togglePickerFolder(choiceID) {
        if (!pickerTrigger || !pickerFilename) return;
        if (busy.has(pickerFilename) || pickerCreating) return;
        if (!folderExists(choiceID)) return;
        var desired = pickerDraftSelection();
        var at = desired.indexOf(choiceID);
        if (at >= 0) desired.splice(at, 1);
        else desired.push(choiceID);
        pickerDraft = desired;
        refreshPicker(choiceID);
    }
    /* Apply the pending selection when Done is pressed. The final set is sent
       in one request: a non-empty selection favorites the video into exactly
       those folders, while an empty selection unfavorites it (only when it was
       actually favorited; otherwise there is nothing to send). On failure the
       popover and the pending selection stay so the user can retry. */
    function applyPickerDone() {
        if (!pickerTrigger || !pickerFilename) return;
        var filename = pickerFilename;
        var trigger = pickerTrigger;
        var popover = popoverEl;
        var cardTrigger = isCardTrigger(trigger);
        if (busy.has(filename) || pickerCreating) return;
        var desired = pickerDraftSelection();
        var payload = desired.length
            ? { favorited: true, folder_ids: desired }
            : { favorited: false };
        performFavoriteChange(filename, payload, {
            trigger: trigger,
            errorKey: 'library.favorite_failed',
            toastScope: 'folder',
            focusAfterRemove: cardTrigger
        }).then(function (result) {
            if (!result) return;
            /* The popover was dismissed or replaced while the request ran:
               never touch a newer picker or steal focus from the page. */
            if (!popoverEl || popoverEl !== popover || pickerTrigger !== trigger) return;
            if (result.status === 'unauthorized' || result.status === 'login') {
                closePicker(false);
                openLoginThenReopenPicker(trigger);
                return;
            }
            if (result.status !== 'ok' && result.status !== 'noop') {
                /* Error (already toasted with the server message) or busy:
                   keep the popover open with the pending selection intact. */
                refreshPicker();
                return;
            }
            if (cardTrigger) {
                /* The card can disappear from the current folder tab (or be
                   removed entirely) once the selection is applied: close the
                   popover and hand focus to the next visible card. */
                var card = trigger.closest ? trigger.closest('[data-favorite-card]') : null;
                var gone = !document.contains(trigger) || !card || card.hidden;
                if (gone) {
                    var activeEl = document.activeElement;
                    var moved = !!(activeEl && activeEl !== document.body && activeEl !== document.documentElement
                        && !(popoverEl && popoverEl.contains(activeEl)));
                    var nextCard = card ? nextVisibleCard(card) : null;
                    closePicker(false);
                    if (result.status === 'ok' && !moved) {
                        focusEl(nextCard ? focusTargetForCard(nextCard) : pageFocusFallback());
                    }
                    return;
                }
            }
            closePicker(true);
        });
    }
    function removeFromPicker() {
        if (!pickerTrigger || !pickerFilename) return;
        var filename = pickerFilename;
        var trigger = pickerTrigger;
        var cardTrigger = isCardTrigger(trigger);
        if (busy.has(filename) || pickerCreating) return;
        performFavoriteChange(filename, { favorited: false }, {
            trigger: trigger,
            errorKey: 'library.favorite_failed',
            toastScope: 'folder',
            focusAfterRemove: cardTrigger
        }).then(function (result) {
            if (!result) return;
            if (result.status === 'ok' || result.status === 'noop') {
                if (popoverEl && pickerTrigger === trigger) closePicker(!cardTrigger);
            } else if (result.status === 'unauthorized' || result.status === 'login') {
                if (popoverEl && pickerTrigger === trigger) closePicker(false);
                openLoginThenReopenPicker(trigger);
            }
        });
    }
    function openLoginThenReopenPicker(trigger) {
        openFavoriteLogin(trigger, function () {
            if (document.contains(trigger)) openPicker(trigger);
        });
    }
    function handlePopoverKeydown(event) {
        if (!popoverEl) return;
        var key = event.key;
        var active = document.activeElement;
        var inside = !!(active && popoverEl.contains(active));
        if (pickerCreateOpen()) {
            if (key === 'Escape' || key === 'Esc') {
                event.preventDefault();
                event.stopPropagation();
                if (!pickerCreating) closePickerCreateForm(true);
                return;
            }
            if (key === 'Tab') {
                var formEl = popoverEl.querySelector('[data-favorite-create-form]');
                var focusables = formEl ? toArray(formEl.querySelectorAll('input:not([disabled]), button:not([disabled])')) : [];
                if (focusables.length) {
                    event.preventDefault();
                    event.stopPropagation();
                    var at = focusables.indexOf(active);
                    var nextAt = event.shiftKey
                        ? (at <= 0 ? focusables[focusables.length - 1] : focusables[at - 1])
                        : (at < 0 || at >= focusables.length - 1 ? focusables[0] : focusables[at + 1]);
                    focusEl(nextAt, true);
                }
                return;
            }
            /* Typing, cursor keys, Home/End and Enter belong to the input. */
            return;
        }
        if (key === 'Escape' || key === 'Esc') {
            event.preventDefault();
            event.stopPropagation();
            closePicker(true);
            return;
        }
        if (key === 'Tab') {
            event.preventDefault();
            event.stopPropagation();
            closePicker(true);
            return;
        }
        if (!inside && active !== pickerTrigger) return;
        if (key !== 'ArrowDown' && key !== 'ArrowUp' && key !== 'Home' && key !== 'End') return;
        event.preventDefault();
        event.stopPropagation();
        var items = toArray(popoverEl.querySelectorAll('.favorite-folder-option'));
        if (!items.length) return;
        var index = items.indexOf(active);
        var next;
        if (key === 'Home') next = items[0];
        else if (key === 'End') next = items[items.length - 1];
        else if (key === 'ArrowDown') next = index < 0 ? items[0] : items[(index + 1) % items.length];
        else next = index < 0 ? items[items.length - 1] : items[(index - 1 + items.length) % items.length];
        focusEl(next);
        if (next && next.scrollIntoView) {
            try { next.scrollIntoView({ block: 'nearest' }); } catch (err) { try { next.scrollIntoView(false); } catch (err2) {} }
        }
    }
    function handleViewportScroll(event) {
        if (!popoverEl) return;
        /* A scroll that was already queued when the trigger was tapped (for
           example a fast scroll-then-click on a card) must not close the menu
           the moment it opens. */
        if (Date.now() - pickerOpenedAt < 250) return;
        /* Keep the inline create form open through mobile keyboard resizes or
           any incidental scrolling while the user is typing. */
        if (pickerCreateOpen()) return;
        var target = event.target;
        if (target && target.nodeType === 1 && (target === popoverEl || popoverEl.contains(target))) return;
        closePicker(true);
    }
    function handleViewportResize() {
        if (!popoverEl) return;
        if (pickerCreateOpen()) {
            if (pickerTrigger) positionPopover(popoverEl, pickerTrigger);
            return;
        }
        closePicker(true);
    }

    /* ------------------------------------------------------------ favorites page rendering */

    function normalizeActiveTab() {
        if (activeFolderTab === 'all') return;
        if (!folderExists(Number(activeFolderTab))) {
            activeFolderTab = folderExists(defaultFolderID) ? String(defaultFolderID) : 'all';
        }
    }
    function paintTabs() {
        toArray(document.querySelectorAll('#favoriteFolderTabs .folder-tab[data-folder-tab]')).forEach(function (tab) {
            var active = tab.getAttribute('data-folder-tab') === activeFolderTab;
            tab.classList.toggle('is-active', active);
            tab.setAttribute('aria-selected', active ? 'true' : 'false');
            tab.setAttribute('tabindex', active ? '0' : '-1');
        });
    }
    function makeFolderTab(tabValue, label, count, isDefault, active) {
        var tab = document.createElement('button');
        tab.type = 'button';
        tab.className = 'folder-tab' + (active ? ' is-active' : '');
        tab.setAttribute('role', 'tab');
        tab.setAttribute('aria-selected', active ? 'true' : 'false');
        tab.setAttribute('tabindex', active ? '0' : '-1');
        tab.setAttribute('data-folder-tab', String(tabValue));

        var name = document.createElement('span');
        name.className = 'folder-tab-name';
        name.textContent = label;
        tab.appendChild(name);

        if (isDefault) {
            var badge = document.createElement('span');
            badge.className = 'folder-default-badge';
            badge.textContent = txt('library.default_folder_badge');
            tab.appendChild(badge);
        }
        var countEl = document.createElement('span');
        countEl.className = 'folder-tab-count';
        countEl.setAttribute('data-folder-count', String(tabValue));
        countEl.textContent = String(count);
        tab.appendChild(countEl);
        return tab;
    }
    function renderTabs() {
        var tabsEl = byId('favoriteFolderTabs');
        if (!tabsEl) return;
        var counts = folderCounts();
        var frag = document.createDocumentFragment();
        frag.appendChild(makeFolderTab('all', txt('library.folder_all'), favoriteSet.size, false, activeFolderTab === 'all'));
        folders.forEach(function (folder) {
            var key = String(folder.id);
            frag.appendChild(makeFolderTab(key, folder.name, counts[folder.id] || 0, folder.isDefault, activeFolderTab === key));
        });
        tabsEl.innerHTML = '';
        tabsEl.appendChild(frag);
    }
    function folderIconButton(attribute, folderID, label, iconMarkup, extraClass) {
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'folder-icon-btn' + (extraClass ? ' ' + extraClass : '');
        btn.setAttribute(attribute, String(folderID));
        btn.setAttribute('aria-label', label);
        btn.title = label;
        btn.innerHTML = iconMarkup;
        return btn;
    }
    function renderManageList() {
        var listEl = byId('folderManageList');
        if (!listEl) return;
        editingFolderID = 0;
        var counts = folderCounts();
        var frag = document.createDocumentFragment();
        folders.forEach(function (folder) {
            var row = document.createElement('div');
            row.className = 'folder-manage-row' + (folder.isDefault ? ' is-default' : '');
            row.setAttribute('data-folder-row', String(folder.id));
            row.setAttribute('role', 'listitem');

            if (folder.isDefault) {
                var pin = document.createElement('span');
                pin.className = 'folder-row-pin';
                pin.setAttribute('aria-hidden', 'true');
                pin.title = txt('library.folder_default_locked');
                pin.innerHTML = ICON.lock;
                row.appendChild(pin);
            } else {
                var handle = document.createElement('button');
                handle.type = 'button';
                handle.className = 'folder-drag-handle';
                handle.setAttribute('data-folder-drag', String(folder.id));
                handle.setAttribute('aria-label', fmt('library.folder_drag', { name: folder.name }, 'Drag to reorder'));
                handle.title = fmt('library.folder_drag_keyboard', { name: folder.name }, '');
                handle.innerHTML = ICON.grip;
                row.appendChild(handle);
            }

            var folderIcon = document.createElement('span');
            folderIcon.className = 'folder-row-folder-icon';
            folderIcon.setAttribute('aria-hidden', 'true');
            folderIcon.innerHTML = ICON.folder;
            row.appendChild(folderIcon);

            var nameEl = document.createElement('span');
            nameEl.className = 'folder-manage-name';
            nameEl.appendChild(document.createTextNode(folder.name));
            if (folder.isDefault) {
                nameEl.appendChild(document.createTextNode(' '));
                var badge = document.createElement('span');
                badge.className = 'folder-default-badge';
                badge.textContent = txt('library.default_folder_badge');
                nameEl.appendChild(badge);
            }
            row.appendChild(nameEl);

            var countEl = document.createElement('span');
            countEl.className = 'folder-manage-count muted';
            countEl.textContent = String(counts[folder.id] || 0);
            row.appendChild(countEl);

            if (!folder.isDefault) {
                var actions = document.createElement('span');
                actions.className = 'folder-row-actions';
                actions.appendChild(folderIconButton('data-folder-rename', folder.id, txt('library.folder_rename'), ICON.pencil, ''));
                actions.appendChild(folderIconButton('data-folder-delete', folder.id, txt('library.folder_delete'), ICON.trash, 'is-danger'));
                row.appendChild(actions);
            }
            frag.appendChild(row);
        });
        listEl.innerHTML = '';
        listEl.appendChild(frag);
    }
    function syncCardFoldersFromState() {
        allCards().forEach(function (card) {
            var filename = card.getAttribute('data-favorite-card');
            if (!filename) return;
            var ids = favoriteSet.has(filename) ? favoriteFoldersFor(filename)
                : (folderExists(defaultFolderID) ? [defaultFolderID] : []);
            card.setAttribute('data-favorite-folder', String(ids.length ? ids[0] : 0));
            card.setAttribute('data-favorite-folders', ids.join(','));
        });
        paintCardTriggers();
    }
    function refreshFolderCounts() {
        if (!hasFavoritesPage()) return;
        var counts = folderCounts();
        var total = favoriteSet.size;
        var countEl = byId('favoritesCount');
        if (countEl) countEl.textContent = fmt('library.favorites_count', { count: total }, total + ' saved');
        toArray(document.querySelectorAll('[data-folder-count]')).forEach(function (el) {
            var key = el.getAttribute('data-folder-count');
            if (key === 'all') {
                el.textContent = String(total);
            } else {
                el.textContent = String(counts[key] == null ? 0 : counts[key]);
            }
        });
        toArray(document.querySelectorAll('#folderManageList [data-folder-row]')).forEach(function (row) {
            var id = row.getAttribute('data-folder-row');
            var countNode = row.querySelector('.folder-manage-count');
            if (countNode) countNode.textContent = String(counts[id] == null ? 0 : counts[id]);
        });
        paintTabs();
    }
    function applyFilter() {
        var page = byId('favoritesPage');
        if (!page) return;
        var total = favoriteSet.size;
        var visible = 0;
        var cards = allCards();
        cards.forEach(function (card) {
            var filename = card.getAttribute('data-favorite-card');
            var ids = favoriteSet.has(filename) ? favoriteFoldersFor(filename)
                : normalizeIDList(card.getAttribute('data-favorite-folders') || card.getAttribute('data-favorite-folder'));
            var show = activeFolderTab === 'all' || ids.map(String).indexOf(activeFolderTab) >= 0;
            card.hidden = !show;
            if (show) visible++;
        });
        var grid = byId('favoritesGrid');
        var empty = byId('favoriteEmptyState');
        var folderEmpty = byId('favoriteFolderEmptyState');
        if (grid) grid.hidden = visible === 0;
        if (empty) empty.hidden = total > 0;
        if (folderEmpty) folderEmpty.hidden = !(total > 0 && visible === 0);
        paintTabs();
    }
    function updateFavoritesPage() {
        if (!hasFavoritesPage()) return;
        refreshFolderCounts();
        applyFilter();
    }
    function renderFolders() {
        normalizeActiveTab();
        renderTabs();
        renderManageList();
        syncCardFoldersFromState();
        hideDeleteConfirm(false);
        updateCreateFormState();
        updateFoldersDataScript();
        updateFavoritesPage();
        paintAll();
    }

    /* ------------------------------------------------------------ favorites page focus helpers */

    function focusTargetForCard(card) {
        if (!card) return null;
        return card.querySelector('.favorite-title') || card.querySelector('a, button, select, input') || card;
    }
    function nextVisibleCard(card) {
        if (!card) return null;
        var sibling = card.nextElementSibling;
        while (sibling) {
            if (sibling.nodeType === 1 && sibling.hasAttribute('data-favorite-card') && !sibling.hidden) return sibling;
            sibling = sibling.nextElementSibling;
        }
        sibling = card.previousElementSibling;
        while (sibling) {
            if (sibling.nodeType === 1 && sibling.hasAttribute('data-favorite-card') && !sibling.hidden) return sibling;
            sibling = sibling.previousElementSibling;
        }
        return null;
    }
    function pageFocusFallback() {
        var heading = byId('favoritesHeading');
        if (heading) return heading;
        var page = byId('favoritesPage');
        return page ? page.querySelector('h1') : null;
    }
    /* Remove every card for filename and return the element that should take
       focus once the filter/empty states have been refreshed. */
    function removeFavoriteCards(filename) {
        var page = byId('favoritesPage');
        if (!page) return null;
        var cards = allCards();
        var target = null;
        for (var i = 0; i < cards.length; i++) {
            if (cards[i].getAttribute('data-favorite-card') === filename) {
                target = cards[i];
                break;
            }
        }
        if (!target) return null;
        var fallback = nextVisibleCard(target);
        cards.forEach(function (card) {
            if (card.getAttribute('data-favorite-card') === filename && card.parentNode) card.parentNode.removeChild(card);
        });
        return fallback ? focusTargetForCard(fallback) : pageFocusFallback();
    }
    function focusActiveTabOrToggle() {
        var active = document.querySelector('#favoriteFolderTabs .folder-tab.is-active');
        if (active) {
            focusEl(active);
            return;
        }
        var toggle = byId('folderManageToggle');
        if (toggle) focusEl(toggle);
    }

    /* ------------------------------------------------------------ folder manager (create / rename / delete) */

    function setRowBusy(row, pending) {
        if (!row) return;
        row.classList.toggle('is-busy', pending);
        if (pending) row.setAttribute('aria-busy', 'true');
        else row.removeAttribute('aria-busy');
    }
    function rowForFolder(id) {
        var wanted = String(id);
        var rows = toArray(document.querySelectorAll('#folderManageList [data-folder-row]'));
        for (var i = 0; i < rows.length; i++) {
            if (rows[i].getAttribute('data-folder-row') === wanted) return rows[i];
        }
        return null;
    }
    function rowErrorEl(row) {
        if (!row) return null;
        var el = row.querySelector('.folder-row-error');
        if (!el) {
            el = document.createElement('p');
            el.className = 'folder-row-error';
            el.setAttribute('role', 'alert');
            var id = row.getAttribute('data-folder-row');
            if (id) el.id = 'folderRowError-' + id;
            row.appendChild(el);
        }
        return el;
    }
    function showRowError(row, message) {
        if (!row) return;
        var el = rowErrorEl(row);
        if (el) {
            el.textContent = message || '';
            el.hidden = !message;
        }
        row.classList.toggle('has-error', !!message);
        var input = row.querySelector('[data-folder-rename-input]');
        if (input) {
            if (message) {
                input.setAttribute('aria-invalid', 'true');
                input.classList.add('is-invalid');
            } else {
                input.removeAttribute('aria-invalid');
                input.classList.remove('is-invalid');
            }
        }
    }
    function clearRowError(row) {
        showRowError(row, '');
    }
    function setCreateError(message) {
        var error = byId('folderCreateError');
        var input = byId('folderCreateName');
        if (!error) return;
        error.textContent = message || '';
        error.hidden = !message;
        if (input) {
            if (message && !createLimitShown) input.setAttribute('aria-invalid', 'true');
            else input.removeAttribute('aria-invalid');
        }
    }
    function updateCreateFormState() {
        var form = byId('folderCreateForm');
        if (!form) return;
        var input = byId('folderCreateName');
        var submit = form.querySelector('button[type="submit"]');
        var error = byId('folderCreateError');
        var atLimit = folders.length >= MAX_FOLDERS;
        form.classList.toggle('is-limit', atLimit);
        if (input) input.disabled = atLimit;
        if (submit) {
            submit.disabled = atLimit;
            submit.classList.toggle('is-disabled', atLimit);
        }
        if (atLimit) {
            createLimitShown = true;
            if (error) {
                error.textContent = txt('library.folder_limit');
                error.hidden = false;
            }
        } else if (createLimitShown) {
            createLimitShown = false;
            if (error) {
                error.textContent = '';
                error.hidden = true;
            }
            if (input) input.removeAttribute('aria-invalid');
        }
    }
    function hasFolderBusy() {
        return creatingFolder || renamingFolderID !== 0 || deletingFolderID !== 0 || reorderingFolders;
    }
    function hideDeleteConfirm(restoreFocus) {
        var confirm = byId('folderDeleteConfirm');
        var targetID = deleteConfirmID;
        deleteConfirmID = 0;
        if (confirm) confirm.hidden = true;
        var textEl = byId('folderDeleteConfirmText');
        if (textEl) textEl.textContent = '';
        toArray(document.querySelectorAll('#folderManageList [data-folder-row].is-confirming')).forEach(function (row) {
            row.classList.remove('is-confirming');
        });
        if (restoreFocus && targetID) {
            var row = rowForFolder(targetID);
            var deleteBtn = row && row.querySelector('[data-folder-delete]');
            if (deleteBtn) focusEl(deleteBtn);
        }
    }
    function showDeleteConfirm(folderID) {
        var folder = folderByID(folderID);
        var confirm = byId('folderDeleteConfirm');
        var textEl = byId('folderDeleteConfirmText');
        if (!folder || folder.isDefault || !confirm || !textEl) return;
        deleteConfirmID = folder.id;
        toArray(document.querySelectorAll('#folderManageList [data-folder-row]')).forEach(function (row) {
            row.classList.toggle('is-confirming', row.getAttribute('data-folder-row') === String(folder.id));
        });
        textEl.textContent = '\u201C' + folder.name + '\u201D \u2014 ' + txt('library.folder_delete_confirm');
        confirm.hidden = false;
        try { confirm.scrollIntoView({ block: 'nearest' }); } catch (err) { /* older browsers */ }
        var cancel = byId('folderDeleteCancel');
        var confirmBtn = byId('folderDeleteConfirmBtn');
        focusEl(cancel || confirmBtn);
    }
    function enterRenameMode(folderID) {
        if (hasFolderBusy() || reorderingFolders || editingFolderID) return;
        var folder = folderByID(folderID);
        if (!folder || folder.isDefault) return;
        var row = rowForFolder(folderID);
        if (!row) return;
        hideDeleteConfirm(false);
        editingFolderID = folderID;
        row.classList.add('is-editing');
        var nameEl = row.querySelector('.folder-manage-name');
        if (nameEl) nameEl.hidden = true;
        var countEl = row.querySelector('.folder-manage-count');
        var input = document.createElement('input');
        input.className = 'folder-rename-input';
        input.type = 'text';
        input.setAttribute('maxlength', String(MAX_FOLDER_NAME));
        input.value = folder.name;
        input.setAttribute('data-folder-rename-input', String(folderID));
        input.setAttribute('aria-label', txt('library.folder_rename') + ' ' + folder.name);
        input.id = 'folderRenameInput-' + folderID;
        input.setAttribute('aria-describedby', 'folderRowError-' + folderID);
        row.insertBefore(input, nameEl || countEl || null);
        var actions = row.querySelector('.folder-row-actions');
        if (actions) {
            actions.innerHTML = '';
            actions.appendChild(folderIconButton('data-folder-rename-save', folderID, txt('library.folder_save'), ICON.check, 'is-save'));
            actions.appendChild(folderIconButton('data-folder-rename-cancel', folderID, txt('library.folder_cancel'), ICON.close, ''));
        }
        var handle = row.querySelector('[data-folder-drag]');
        if (handle) handle.disabled = true;
        focusEl(input, true);
        try { input.select(); } catch (err) { /* older browsers */ }
    }
    function cancelRenameMode(restoreFocus) {
        if (!editingFolderID || renamingFolderID) return;
        var id = editingFolderID;
        editingFolderID = 0;
        renderManageList();
        if (restoreFocus) {
            var row = rowForFolder(id);
            var renameBtn = row && row.querySelector('[data-folder-rename]');
            if (renameBtn) focusEl(renameBtn, true);
        }
    }
    function submitRename(folderID) {
        if (hasFolderBusy()) return;
        var folder = folderByID(folderID);
        if (!folder || folder.isDefault) return;
        var row = rowForFolder(folderID);
        if (!row) return;
        var input = row.querySelector('[data-folder-rename-input]');
        if (!input) return;
        var name = trimString(input.value);
        clearRowError(row);
        if (!name || runeLength(name) > MAX_FOLDER_NAME) {
            showRowError(row, txt('library.folder_invalid_name'));
            focusEl(input, true);
            return;
        }
        if (name === folder.name) {
            cancelRenameMode(true);
            return;
        }
        renamingFolderID = folderID;
        setRowBusy(row, true);
        input.readOnly = true;
        var rowButtons = toArray(row.querySelectorAll('[data-folder-rename-save], [data-folder-rename-cancel]'));
        rowButtons.forEach(function (btn) { btn.disabled = true; });
        postJSON('/api/favorite-folders/' + encodeURIComponent(String(folderID)) + '/rename', { name: name }).then(function (result) {
            renamingFolderID = 0;
            if (result.status === 401) {
                input.readOnly = false;
                setRowBusy(row, false);
                rowButtons.forEach(function (btn) { btn.disabled = false; });
                openFavoriteLogin(input, function () { refreshFromServer(); });
                return;
            }
            if (!result.ok) {
                input.readOnly = false;
                setRowBusy(row, false);
                rowButtons.forEach(function (btn) { btn.disabled = false; });
                var message = (result.data && result.data.error) || txt('library.folder_failed');
                showRowError(row, message);
                focusEl(input, true);
                if (result.status === 404) refreshFromServer();
                return;
            }
            setFoldersFromPayload(result.data);
            stateEpoch++;
            normalizeActiveTab();
            editingFolderID = 0;
            renderFolders();
            toast(txt('library.folder_renamed'));
            var newRow = rowForFolder(folderID);
            var renameBtn = newRow && newRow.querySelector('[data-folder-rename]');
            if (renameBtn) focusEl(renameBtn, true);
            else {
                var toggle = byId('folderManageToggle');
                if (toggle) focusEl(toggle, true);
            }
        }).catch(function (err) {
            renamingFolderID = 0;
            input.readOnly = false;
            setRowBusy(row, false);
            rowButtons.forEach(function (btn) { btn.disabled = false; });
            warn('favorites: rename failed', err);
            showRowError(row, txt('library.folder_failed'));
            focusEl(input, true);
        });
    }

    /* ------------------------------------------------------------ folder manager: drag / keyboard ordering */

    function customFolderRows() {
        return toArray(document.querySelectorAll('#folderManageList [data-folder-row]')).filter(function (row) {
            return !row.classList.contains('is-default');
        });
    }
    function folderOrderFromDom() {
        return customFolderRows().map(function (row) { return Number(row.getAttribute('data-folder-row')); });
    }
    function folderOrderFromState() {
        return folders.filter(function (folder) { return !folder.isDefault; }).map(function (folder) { return folder.id; });
    }
    function focusFolderHandle(folderID) {
        var row = rowForFolder(folderID);
        var handle = row && row.querySelector('[data-folder-drag]');
        if (handle) focusEl(handle, true);
    }
    function saveFolderOrder(newOrder, focusID) {
        if (reorderingFolders) return;
        var list = byId('folderManageList');
        reorderingFolders = true;
        if (list) list.classList.add('is-saving');
        postJSON('/api/favorite-folders/reorder', { folder_ids: newOrder }).then(function (result) {
            reorderingFolders = false;
            if (list) list.classList.remove('is-saving');
            if (result.status === 401) {
                renderManageList();
                openFavoriteLogin(byId('folderManageToggle') || document.activeElement, function () { refreshFromServer(); });
                return;
            }
            if (!result.ok) {
                renderManageList();
                toast((result.data && result.data.error) || txt('library.folder_order_invalid'), true);
                focusFolderHandle(focusID);
                return;
            }
            setFoldersFromPayload(result.data);
            stateEpoch++;
            normalizeActiveTab();
            renderFolders();
            toast(txt('library.folder_reordered'));
            focusFolderHandle(focusID);
        }).catch(function (err) {
            reorderingFolders = false;
            if (list) list.classList.remove('is-saving');
            warn('favorites: reorder folders failed', err);
            renderManageList();
            toast(txt('library.folder_order_invalid'), true);
            focusFolderHandle(focusID);
        });
    }
    function moveFolderByKeyboard(folderID, direction) {
        if (hasFolderBusy() || reorderingFolders || editingFolderID || deleteConfirmID) return;
        var order = folderOrderFromState();
        var index = order.indexOf(folderID);
        if (index < 0) return;
        var target = index + direction;
        if (target < 0 || target >= order.length) return;
        var next = order.slice();
        next[index] = order[target];
        next[target] = order[index];
        saveFolderOrder(next, folderID);
    }
    function updateFolderDragPosition() {
        if (!dragState) return;
        var y = dragState.lastY;
        var vh = window.innerHeight || document.documentElement.clientHeight || 0;
        var ghostH = dragState.ghost.offsetHeight || 46;
        var top = Math.max(6, Math.min(vh - ghostH - 6, y - dragState.offsetY));
        dragState.ghost.style.top = Math.round(top) + 'px';
        var rows = customFolderRows().filter(function (row) { return row !== dragState.row; });
        var list = byId('folderManageList');
        if (!list) return;
        var before = null;
        for (var i = 0; i < rows.length; i++) {
            var rect = rows[i].getBoundingClientRect();
            if (y < rect.top + rect.height / 2) { before = rows[i]; break; }
        }
        if (before) {
            if (dragState.row.nextElementSibling !== before || dragState.row.parentNode !== list) {
                list.insertBefore(dragState.row, before);
            }
        } else if (rows.length) {
            var last = rows[rows.length - 1];
            if (last.nextElementSibling !== dragState.row || dragState.row.parentNode !== list) {
                list.insertBefore(dragState.row, last.nextElementSibling);
            }
        }
    }
    function folderDragAutoScroll() {
        if (!dragState || !dragState.moved) return;
        var vh = window.innerHeight || document.documentElement.clientHeight || 0;
        var edge = 64;
        var delta = 0;
        if (dragState.lastY < edge) delta = -Math.max(4, Math.ceil((edge - dragState.lastY) / 6));
        else if (dragState.lastY > vh - edge) delta = Math.max(4, Math.ceil((dragState.lastY - (vh - edge)) / 6));
        if (!delta) return;
        window.scrollBy(0, delta);
        updateFolderDragPosition();
    }
    function startFolderDrag(event) {
        if (dragState || reorderingFolders || editingFolderID || deleteConfirmID || hasFolderBusy()) return;
        if (event.pointerType === 'mouse' && event.button !== 0) return;
        var target = event.target;
        var handle = target && target.closest ? target.closest('[data-folder-drag]') : null;
        if (!handle) return;
        var row = handle.closest('[data-folder-row]');
        if (!row || row.classList.contains('is-default')) return;
        event.preventDefault();
        var rect = row.getBoundingClientRect();
        var ghost = row.cloneNode(true);
        ghost.classList.add('folder-drag-ghost');
        ghost.classList.remove('is-dragging');
        ghost.removeAttribute('data-folder-row');
        toArray(ghost.querySelectorAll('input, button')).forEach(function (el) { el.disabled = true; el.tabIndex = -1; });
        ghost.style.width = rect.width + 'px';
        ghost.style.left = rect.left + 'px';
        ghost.style.top = rect.top + 'px';
        document.body.appendChild(ghost);
        row.classList.add('is-dragging');
        document.body.classList.add('folder-dragging');
        dragState = {
            row: row,
            handle: handle,
            ghost: ghost,
            pointerId: event.pointerId,
            startX: event.clientX,
            startY: event.clientY,
            lastY: event.clientY,
            offsetY: event.clientY - rect.top,
            moved: false,
            folderID: Number(row.getAttribute('data-folder-row')),
            originOrder: folderOrderFromState(),
            scrollTimer: 0
        };
        try {
            if (handle.setPointerCapture) handle.setPointerCapture(event.pointerId);
        } catch (err) { /* pointer capture is a progressive enhancement */ }
        document.addEventListener('pointermove', handleFolderDragMove);
        document.addEventListener('pointerup', handleFolderDragEnd);
        document.addEventListener('pointercancel', handleFolderDragCancel);
        document.addEventListener('keydown', handleFolderDragKey, true);
        dragState.scrollTimer = window.setInterval(folderDragAutoScroll, 70);
    }
    function handleFolderDragMove(event) {
        if (!dragState || event.pointerId !== dragState.pointerId) return;
        var dx = event.clientX - dragState.startX;
        var dy = event.clientY - dragState.startY;
        if (!dragState.moved) {
            if (Math.abs(dx) < 5 && Math.abs(dy) < 5) return;
            dragState.moved = true;
        }
        event.preventDefault();
        dragState.lastY = event.clientY;
        updateFolderDragPosition();
    }
    function handleFolderDragEnd(event) {
        if (!dragState || event.pointerId !== dragState.pointerId) return;
        event.preventDefault();
        endFolderDrag(false);
    }
    function handleFolderDragCancel(event) {
        if (!dragState || event.pointerId !== dragState.pointerId) return;
        endFolderDrag(true);
    }
    function handleFolderDragKey(event) {
        if (!dragState) return;
        if (event.key === 'Escape' || event.key === 'Esc') {
            event.preventDefault();
            event.stopPropagation();
            endFolderDrag(true);
        }
    }
    function endFolderDrag(cancelled) {
        var state = dragState;
        if (!state) return;
        dragState = null;
        if (state.scrollTimer) window.clearInterval(state.scrollTimer);
        document.removeEventListener('pointermove', handleFolderDragMove);
        document.removeEventListener('pointerup', handleFolderDragEnd);
        document.removeEventListener('pointercancel', handleFolderDragCancel);
        document.removeEventListener('keydown', handleFolderDragKey, true);
        try {
            if (state.handle.releasePointerCapture) state.handle.releasePointerCapture(state.pointerId);
        } catch (err) { /* ignore */ }
        if (state.ghost && state.ghost.parentNode) state.ghost.parentNode.removeChild(state.ghost);
        document.body.classList.remove('folder-dragging');
        if (state.row) state.row.classList.remove('is-dragging');
        var list = byId('folderManageList');
        if (list) list.classList.remove('is-saving');
        var newOrder = folderOrderFromDom();
        var changed = newOrder.join(',') !== state.originOrder.join(',');
        if (cancelled || !changed) {
            renderManageList();
            focusFolderHandle(state.folderID);
            return;
        }
        if (newOrder.length !== folderOrderFromState().length) {
            renderManageList();
            return;
        }
        saveFolderOrder(newOrder, state.folderID);
    }
    function handleManageListClick(event) {
        var target = event.target;
        if (!target || !target.closest) return;
        var saveBtn = target.closest('[data-folder-rename-save]');
        if (saveBtn) {
            event.preventDefault();
            submitRename(Number(saveBtn.getAttribute('data-folder-rename-save')));
            return;
        }
        var cancelBtn = target.closest('[data-folder-rename-cancel]');
        if (cancelBtn) {
            event.preventDefault();
            cancelRenameMode(true);
            return;
        }
        var renameBtn = target.closest('[data-folder-rename]');
        if (renameBtn) {
            event.preventDefault();
            enterRenameMode(Number(renameBtn.getAttribute('data-folder-rename')));
            return;
        }
        var deleteBtn = target.closest('[data-folder-delete]');
        if (deleteBtn) {
            event.preventDefault();
            if (hasFolderBusy() || editingFolderID || deleteConfirmID) return;
            var id = Number(deleteBtn.getAttribute('data-folder-delete'));
            var folder = folderByID(id);
            if (!folder || folder.isDefault) return;
            showDeleteConfirm(id);
        }
    }
    function handleManageListKeydown(event) {
        var target = event.target;
        if (!target || !target.getAttribute) return;
        var dragID = target.getAttribute('data-folder-drag');
        if (dragID != null) {
            if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
                event.preventDefault();
                moveFolderByKeyboard(Number(dragID), event.key === 'ArrowUp' ? -1 : 1);
            }
            return;
        }
        var rawID = target.getAttribute('data-folder-rename-input');
        if (rawID == null) return;
        var id = Number(rawID);
        if (event.key === 'Enter') {
            event.preventDefault();
            submitRename(id);
        } else if (event.key === 'Escape' || event.key === 'Esc') {
            event.preventDefault();
            cancelRenameMode(true);
        }
    }
    function closeFolderManager(restoreFocus) {
        var panel = byId('folderManagePanel');
        var toggle = byId('folderManageToggle');
        if (!panel || !toggle) return;
        editingFolderID = 0;
        hideDeleteConfirm(false);
        panel.hidden = true;
        toggle.setAttribute('aria-expanded', 'false');
        toggle.classList.remove('is-open');
        createLimitShown = false;
        setCreateError('');
        renderManageList();
        if (restoreFocus) focusEl(toggle, true);
    }
    function handleManageToggle() {
        var panel = byId('folderManagePanel');
        var toggle = byId('folderManageToggle');
        if (!panel || !toggle) return;
        var willOpen = panel.hidden;
        if (willOpen) {
            panel.hidden = false;
            toggle.setAttribute('aria-expanded', 'true');
            toggle.classList.add('is-open');
            hideDeleteConfirm(false);
            createLimitShown = false;
            setCreateError('');
            renderFolders();
        } else {
            closeFolderManager(false);
        }
    }
    function handleCreateSubmit(event) {
        if (event) event.preventDefault();
        if (hasFolderBusy()) return;
        var form = byId('folderCreateForm');
        var input = byId('folderCreateName');
        if (!form || !input) return;
        if (editingFolderID) cancelRenameMode(false);
        var submit = form.querySelector('button[type="submit"]');
        if (!isLoggedIn()) {
            openFavoriteLogin(input, function () { refreshFromServer(); });
            return;
        }
        if (folders.length >= MAX_FOLDERS) {
            updateCreateFormState();
            return;
        }
        var name = trimString(input.value);
        if (!name || runeLength(name) > MAX_FOLDER_NAME) {
            setCreateError(txt('library.folder_invalid_name'));
            focusEl(input);
            return;
        }
        creatingFolder = true;
        form.classList.add('is-busy');
        form.setAttribute('aria-busy', 'true');
        if (submit) {
            submit.classList.add('is-busy');
            submit.setAttribute('aria-disabled', 'true');
        }
        setCreateError('');
        postJSON('/api/favorite-folders', { name: name }).then(function (result) {
            creatingFolder = false;
            form.classList.remove('is-busy');
            form.removeAttribute('aria-busy');
            if (submit) {
                submit.classList.remove('is-busy');
                submit.removeAttribute('aria-disabled');
            }
            if (result.status === 401) {
                openFavoriteLogin(input, function () { refreshFromServer(); });
                return;
            }
            if (!result.ok) {
                var message = (result.data && result.data.error) || txt('library.folder_failed');
                setCreateError(message);
                focusEl(input);
                if (result.status === 409) refreshFromServer();
                return;
            }
            var data = result.data || {};
            var applied = setFoldersFromPayload(data);
            if (!applied && data.folder) {
                folders = folders.concat(normalizeFolders([data.folder]));
                defaultFolderID = resolveDefaultID(folders, defaultFolderID);
                normalizeFolderAssignments();
                updateFoldersDataScript();
            }
            stateEpoch++;
            normalizeActiveTab();
            input.value = '';
            createLimitShown = false;
            setCreateError('');
            renderFolders();
            toast(txt('library.folder_created'));
            if (!input.disabled) {
                focusEl(input);
            } else {
                var toggle = byId('folderManageToggle');
                if (toggle) focusEl(toggle);
            }
        }).catch(function (err) {
            creatingFolder = false;
            form.classList.remove('is-busy');
            form.removeAttribute('aria-busy');
            if (submit) {
                submit.classList.remove('is-busy');
                submit.removeAttribute('aria-disabled');
            }
            warn('favorites: create folder failed', err);
            setCreateError(txt('library.folder_failed'));
            focusEl(input);
        });
    }
    function handleDeleteConfirmClick() {
        if (!deleteConfirmID || deletingFolderID !== 0 || hasFolderBusy()) return;
        var folder = folderByID(deleteConfirmID);
        if (!folder || folder.isDefault) {
            hideDeleteConfirm(true);
            return;
        }
        var id = folder.id;
        var confirmBtn = byId('folderDeleteConfirmBtn');
        var cancelBtn = byId('folderDeleteCancel');
        var row = rowForFolder(id);
        deletingFolderID = id;
        if (confirmBtn) {
            confirmBtn.classList.add('is-busy');
            confirmBtn.setAttribute('aria-busy', 'true');
            confirmBtn.setAttribute('aria-disabled', 'true');
        }
        if (cancelBtn) cancelBtn.setAttribute('aria-disabled', 'true');
        if (row) setRowBusy(row, true);
        postJSON('/api/favorite-folders/' + encodeURIComponent(String(id)) + '/delete', {}).then(function (result) {
            deletingFolderID = 0;
            if (confirmBtn) {
                confirmBtn.classList.remove('is-busy');
                confirmBtn.removeAttribute('aria-busy');
                confirmBtn.removeAttribute('aria-disabled');
            }
            if (cancelBtn) cancelBtn.removeAttribute('aria-disabled');
            if (row) setRowBusy(row, false);
            if (result.status === 401) {
                hideDeleteConfirm(false);
                openFavoriteLogin(byId('folderManageToggle') || document.activeElement, function () { refreshFromServer(); });
                return;
            }
            if (!result.ok) {
                var message = (result.data && result.data.error) || txt('library.folder_failed');
                toast(message, true);
                if (result.status === 404) {
                    hideDeleteConfirm(false);
                    refreshFromServer();
                }
                return;
            }
            setFoldersFromPayload(result.data);
            stateEpoch++;
            normalizeActiveTab();
            renderFolders();
            toast(txt('library.folder_deleted'));
            focusActiveTabOrToggle();
        }).catch(function (err) {
            deletingFolderID = 0;
            if (confirmBtn) {
                confirmBtn.classList.remove('is-busy');
                confirmBtn.removeAttribute('aria-busy');
                confirmBtn.removeAttribute('aria-disabled');
            }
            if (cancelBtn) cancelBtn.removeAttribute('aria-disabled');
            if (row) setRowBusy(row, false);
            warn('favorites: delete folder failed', err);
            toast(txt('library.folder_failed'), true);
        });
    }
    function handleTabClick(event) {
        var target = event.target;
        var tab = target && target.closest ? target.closest('.folder-tab[data-folder-tab]') : null;
        if (!tab) return;
        event.preventDefault();
        var value = tab.getAttribute('data-folder-tab');
        if (!value) return;
        if (value !== 'all' && !folderExists(Number(value))) {
            normalizeActiveTab();
        } else {
            activeFolderTab = value;
        }
        updateFavoritesPage();
    }
    function handleTabKeydown(event) {
        var key = event.key;
        if (key !== 'ArrowLeft' && key !== 'ArrowRight' && key !== 'Home' && key !== 'End') return;
        var tabs = toArray(document.querySelectorAll('#favoriteFolderTabs .folder-tab[data-folder-tab]'));
        if (!tabs.length) return;
        var index = tabs.indexOf(document.activeElement);
        if (index < 0) return;
        var nextIndex;
        if (key === 'Home') nextIndex = 0;
        else if (key === 'End') nextIndex = tabs.length - 1;
        else if (key === 'ArrowRight') nextIndex = (index + 1) % tabs.length;
        else nextIndex = (index - 1 + tabs.length) % tabs.length;
        event.preventDefault();
        var next = tabs[nextIndex];
        var value = next.getAttribute('data-folder-tab');
        if (!value) return;
        if (value !== 'all' && !folderExists(Number(value))) normalizeActiveTab();
        else activeFolderTab = value;
        updateFavoritesPage();
        focusEl(next);
    }

    /* ------------------------------------------------------------ favorite mutations */

    function dispatchFavoritesChange(detail) {
        try {
            document.dispatchEvent(new CustomEvent('favorites:change', { detail: detail }));
        } catch (err) { /* CustomEvent unavailable: sync already happened */ }
    }
    function toastForFavoriteChange(kind, folderName, folderScope) {
        if (kind === 'removed') {
            toast(txt('library.favorite_removed'));
            return;
        }
        if (kind === 'removed_folder') {
            if (folderName) toast(fmt('library.favorite_removed_from', { folder: folderName }, 'Removed from {folder}.'));
            else toast(txt('library.favorite_removed'));
            return;
        }
        if (folderScope) {
            if (kind === 'moved') {
                if (folderName) toast(fmt('library.favorite_moved_to', { folder: folderName }, 'Moved to {folder}.'));
                else toast(txt('library.favorite_added'));
                return;
            }
            if (kind === 'added') {
                if (folderName) toast(fmt('library.favorite_added_to', { folder: folderName }, 'Added to {folder}.'));
                else toast(txt('library.favorite_added'));
                return;
            }
        }
        toast(txt(kind === 'added' || kind === 'moved' ? 'library.favorite_added' : 'library.favorite_removed'));
    }
    /* Single favorite mutation path for the player picker, the favorites page
       folder triggers/remove button and legacy toggle buttons. `folder_ids`
       replaces the membership set atomically; legacy `folder_id` callers and
       `favorited:false` keep working. State is only committed after a
       successful response, so failures need no optimistic rollback. */
    function performFavoriteChange(filename, payload, options) {
        options = options || {};
        payload = payload || {};
        if (!filename) return Promise.resolve({ status: 'invalid' });
        if (!isLoggedIn()) return Promise.resolve({ status: 'login' });
        if (busy.has(filename)) return Promise.resolve({ status: 'busy' });
        busy.add(filename);
        paintAll();
        return whenRefreshIdle().then(function () {
            if (!isLoggedIn()) {
                busy.delete(filename);
                paintAll();
                return { status: 'login' };
            }
            var before = {
                favorited: favoriteSet.has(filename),
                folderIDs: favoriteSet.has(filename) ? favoriteFoldersFor(filename) : []
            };
            var desired = !!payload.favorited;
            var requestedIDs = null;
            if (Array.isArray(payload.folder_ids)) requestedIDs = normalizeIDList(payload.folder_ids);
            else if (payload.folder_id != null) requestedIDs = normalizeIDList([payload.folder_id]);
            var sameIDs = function (left, right) {
                if (left.length !== right.length) return false;
                for (var i = 0; i < left.length; i++) if (left[i] !== right[i]) return false;
                return true;
            };
            var noop = false;
            if (!desired) {
                noop = !before.favorited;
            } else if (before.favorited) {
                if (requestedIDs == null) {
                    noop = true;
                } else {
                    var requestedClean = cleanFolderIDs(requestedIDs, folders, 0);
                    noop = requestedClean.length === requestedIDs.length && sameIDs(requestedClean, before.folderIDs);
                }
            }
            if (noop) {
                busy.delete(filename);
                paintAll();
                return { status: 'noop', favorited: before.favorited, folderIDs: before.folderIDs.slice() };
            }
            return postJSON('/api/videos/' + encodeURIComponent(filename) + '/favorite', payload).then(function (result) {
                if (result.status === 401) {
                    busy.delete(filename);
                    paintAll();
                    return { status: 'unauthorized', data: result.data };
                }
                if (!result.ok) {
                    busy.delete(filename);
                    paintAll();
                    var message = (result.data && result.data.error) || txt(options.errorKey || 'library.favorite_failed');
                    toast(message, true);
                    return { status: 'error', statusCode: result.status, message: message };
                }
                var data = result.data || {};
                var nowFavorited = data.favorited != null ? !!data.favorited : desired;
                var folderIDs = [];
                if (nowFavorited) {
                    if (Array.isArray(data.folder_ids)) folderIDs = normalizeIDList(data.folder_ids);
                    else if (data.folder_id != null) folderIDs = normalizeIDList([data.folder_id]);
                    else if (requestedIDs != null) folderIDs = normalizeIDList(requestedIDs);
                    else folderIDs = before.folderIDs.slice();
                    folderIDs = cleanFolderIDs(folderIDs, folders, folderExists(defaultFolderID) ? defaultFolderID : 0);
                    if (!folderIDs.length) folderIDs = before.folderIDs.slice();
                    favoriteSet.add(filename);
                    folderMap[filename] = folderIDs;
                } else {
                    favoriteSet.delete(filename);
                    delete folderMap[filename];
                }
                stateEpoch++;
                busy.delete(filename);
                if (data.count != null && isFinite(Number(data.count))) applyCount(filename, Number(data.count));
                paintAll();
                var added = [];
                var removed = [];
                if (nowFavorited) {
                    folderIDs.forEach(function (id) {
                        if (before.folderIDs.indexOf(id) < 0) added.push(id);
                    });
                    if (before.favorited) {
                        before.folderIDs.forEach(function (id) {
                            if (folderIDs.indexOf(id) < 0) removed.push(id);
                        });
                    }
                }
                var toastKind = '';
                var toastFolder = '';
                if (!nowFavorited) {
                    toastKind = 'removed';
                } else if (!before.favorited) {
                    toastKind = 'added';
                    toastFolder = folderNameByID(added.length ? added[0] : folderIDs[0]);
                } else if (added.length) {
                    toastKind = 'added';
                    toastFolder = folderNameByID(added[0]);
                } else if (removed.length) {
                    toastKind = 'removed_folder';
                    toastFolder = folderNameByID(removed[0]);
                }
                var focusTarget = null;
                if (hasFavoritesPage()) {
                    if (!nowFavorited) {
                        focusTarget = removeFavoriteCards(filename);
                    } else {
                        syncCardFoldersFromState();
                    }
                }
                updateFavoritesPage();
                if (focusTarget && options.focusAfterRemove !== false) focusEl(focusTarget);
                dispatchFavoritesChange({
                    filename: filename,
                    favorited: nowFavorited,
                    folder_id: folderIDs.length ? folderIDs[0] : 0,
                    folder_ids: folderIDs.slice(),
                    folder_name: toastFolder,
                    count: data.count != null ? Number(data.count) : null,
                    action: toastKind
                });
                if (!options.quiet && toastKind) {
                    toastForFavoriteChange(toastKind, toastFolder, options.toastScope === 'folder');
                }
                return {
                    status: 'ok',
                    data: data,
                    favorited: nowFavorited,
                    folderID: folderIDs.length ? folderIDs[0] : 0,
                    folderIDs: folderIDs.slice(),
                    folderName: toastFolder,
                    wasFavorited: before.favorited,
                    wasFolderIDs: before.folderIDs.slice(),
                    toastKind: toastKind
                };
            });
        }).catch(function (err) {
            busy.delete(filename);
            paintAll();
            warn('favorites: update failed', err);
            var fallback = txt(options.errorKey || 'library.favorite_failed');
            toast(fallback, true);
            return { status: 'error', message: fallback };
        });
    }
    function handleRemoveClick(btn, filename) {
        if (busy.has(filename)) return;
        if (!isLoggedIn()) {
            openFavoriteLogin(btn, function () { refreshFromServer(); });
            return;
        }
        performFavoriteChange(filename, { favorited: false }, {
            trigger: btn,
            errorKey: 'library.favorite_failed',
            toastScope: 'simple',
            focusAfterRemove: true
        }).then(function (result) {
            if (result && result.status === 'unauthorized') {
                openFavoriteLogin(btn);
            }
        });
    }
    function handlePickerTriggerClick(btn, filename) {
        if (popoverEl && pickerTrigger === btn) {
            closePicker(true);
            return;
        }
        if (!isLoggedIn()) {
            openPickerAfterLogin(btn);
            return;
        }
        if (busy.has(filename)) return;
        if (popoverEl) closePicker(false);
        openPicker(btn);
    }
    function handleCardTriggerClick(btn, filename) {
        if (!btn || !filename) return;
        if (popoverEl && pickerTrigger === btn) {
            closePicker(true);
            return;
        }
        if (!isLoggedIn()) {
            openPickerAfterLogin(btn);
            return;
        }
        if (busy.has(filename)) return;
        if (popoverEl) closePicker(false);
        openPicker(btn);
    }
    function handleLegacyFavoriteClick(btn, filename) {
        if (busy.has(filename)) return;
        if (!isLoggedIn()) {
            openFavoriteLogin(btn, function () {
                if (!document.contains(btn) || favoriteSet.has(filename)) return;
                performFavoriteChange(filename, { favorited: true }, {
                    trigger: btn,
                    errorKey: 'library.favorite_failed',
                    toastScope: 'simple',
                    quiet: true
                });
            });
            return;
        }
        var desired = !favoriteSet.has(filename);
        performFavoriteChange(filename, { favorited: desired }, {
            trigger: btn,
            errorKey: 'library.favorite_failed',
            toastScope: 'simple'
        }).then(function (result) {
            if (result && result.status === 'unauthorized') {
                openFavoriteLogin(btn, function () { refreshFromServer(); });
            }
        });
    }
    /* ------------------------------------------------------------ server sync */

    function applyServerSnapshot(data) {
        var oldSig = foldersSignature();
        var list = Array.isArray(data.folders) ? normalizeFolders(data.folders) : folders.slice();
        var nextDefault = resolveDefaultID(list, data.default_id);
        var nextSet = new Set();
        (data.favorites || []).forEach(function (item) {
            if (item != null && item !== '') nextSet.add(String(item));
        });
        var assignments = data.assignments && typeof data.assignments === 'object' ? data.assignments : {};
        var matrix = data.folder_assignments && typeof data.folder_assignments === 'object' ? data.folder_assignments : null;
        var fallbackID = folderExistsIn(list, nextDefault) ? nextDefault : 0;
        var nextMap = {};
        nextSet.forEach(function (filename) {
            var ids = null;
            if (matrix && hasOwn(matrix, filename)) ids = normalizeIDList(matrix[filename]);
            else if (assignments[filename] != null) ids = normalizeIDList([assignments[filename]]);
            nextMap[filename] = cleanFolderIDs(ids || [], list, fallbackID);
        });

        /* Cards cannot be synthesized safely here; if another device added a
           favorite while this page was in the bfcache, reload for fresh markup. */
        if (hasFavoritesPage()) {
            var cardFns = {};
            allCards().forEach(function (card) { cardFns[card.getAttribute('data-favorite-card')] = true; });
            var missingCards = false;
            nextSet.forEach(function (filename) {
                if (!cardFns[filename]) missingCards = true;
            });
            if (missingCards) {
                window.location.reload();
                return;
            }
        }

        folders = list;
        defaultFolderID = nextDefault;
        favoriteSet = nextSet;
        folderMap = nextMap;
        updateFoldersDataScript();

        if (hasFavoritesPage()) {
            allCards().forEach(function (card) {
                var filename = card.getAttribute('data-favorite-card');
                if (!favoriteSet.has(filename) && card.parentNode) card.parentNode.removeChild(card);
            });
            normalizeActiveTab();
            if (foldersSignature() !== oldSig) {
                renderFolders();
            } else {
                syncCardFoldersFromState();
                updateFavoritesPage();
            }
        }
        paintAll();
        if (popoverEl && pickerTrigger) {
            var trigger = pickerTrigger;
            /* Refresh the open menu in place so a background sync keeps the
               pending selection instead of resetting it to the saved state. */
            if (isLoggedIn() && document.contains(trigger)) refreshPicker();
            else closePicker(false);
        }
    }
    function refreshFromServer() {
        if (!isLoggedIn()) {
            favoriteSet = new Set();
            folderMap = {};
            if (popoverEl) closePicker(false);
            paintAll();
            return Promise.resolve(null);
        }
        if (refreshInFlight) return refreshInFlight;
        var epochAtStart = stateEpoch;
        var request = fetch('/api/favorites', {
            headers: { 'Accept': 'application/json' },
            credentials: 'same-origin'
        }).then(function (res) {
            if (res.status === 401) {
                /* Session expired. A protected favorites page keeps its rendered
                   cards so an in-place re-login can restore them; elsewhere the
                   buttons fall back to the guest state. */
                if (!hasFavoritesPage()) {
                    favoriteSet = new Set();
                    folderMap = {};
                    if (popoverEl) closePicker(false);
                    paintAll();
                }
                return null;
            }
            if (!res.ok) throw new Error('favorites ' + res.status);
            return res.json();
        }).then(function (data) {
            if (!data || !Array.isArray(data.favorites)) return null;
            if (epochAtStart !== stateEpoch) return favoriteSet;
            applyServerSnapshot(data);
            return favoriteSet;
        }).catch(function (err) {
            warn('favorites sync failed', err);
            return null;
        });
        var wrapped = request.finally(function () {
            if (refreshInFlight === wrapped) refreshInFlight = null;
        });
        refreshInFlight = wrapped;
        return wrapped;
    }

    /* ------------------------------------------------------------ events */

    function handleDocumentClick(event) {
        var target = event.target;
        if (popoverEl) {
            var insidePopover = target && target.closest ? target.closest('.favorite-folder-popover') : null;
            if (!insidePopover) {
                var onTrigger = !!(pickerTrigger && target && target.closest
                    && (target.closest('[data-favorite-filename]') === pickerTrigger
                        || target.closest('[data-favorite-folder-trigger]') === pickerTrigger));
                if (!onTrigger) closePicker(shouldRestoreFocusOnOutsideClick());
            }
        }
        if (!target || !target.closest) return;
        var cardTrigger = target.closest('[data-favorite-folder-trigger]');
        if (cardTrigger) {
            if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
            event.preventDefault();
            handleCardTriggerClick(cardTrigger, cardTrigger.getAttribute('data-favorite-folder-trigger'));
            return;
        }
        var btn = target.closest('[data-favorite-filename]');
        if (!btn) return;
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        var filename = btn.getAttribute('data-favorite-filename');
        if (!filename) return;
        if (btn.getAttribute('data-favorite-remove') === 'true') {
            handleRemoveClick(btn, filename);
            return;
        }
        if (btn.getAttribute('data-favorite-picker') === 'true') {
            handlePickerTriggerClick(btn, filename);
            return;
        }
        handleLegacyFavoriteClick(btn, filename);
    }
    function handleDocumentInput(event) {
        var target = event.target;
        if (!target || !target.getAttribute) return;
        if (target.id === 'folderCreateName') {
            if (!createLimitShown) setCreateError('');
            return;
        }
        if (target.getAttribute('data-folder-rename-input') != null) {
            var row = target.closest ? target.closest('[data-folder-row]') : null;
            if (row) clearRowError(row);
        }
    }
    function bindFavoritesPageEvents() {
        var tabs = byId('favoriteFolderTabs');
        if (tabs) {
            tabs.addEventListener('click', handleTabClick);
            tabs.addEventListener('keydown', handleTabKeydown);
        }
        var toggle = byId('folderManageToggle');
        if (toggle) toggle.addEventListener('click', handleManageToggle);
        var closeBtn = byId('folderManageClose');
        if (closeBtn) closeBtn.addEventListener('click', function () { closeFolderManager(true); });
        var form = byId('folderCreateForm');
        if (form) form.addEventListener('submit', handleCreateSubmit);
        var createInput = byId('folderCreateName');
        if (createInput) createInput.setAttribute('aria-describedby', 'folderCreateError');
        var list = byId('folderManageList');
        if (list) {
            list.addEventListener('click', handleManageListClick);
            list.addEventListener('keydown', handleManageListKeydown);
            list.addEventListener('pointerdown', startFolderDrag);
        }
        var cancel = byId('folderDeleteCancel');
        if (cancel) cancel.addEventListener('click', function () { hideDeleteConfirm(true); });
        var confirmBtn = byId('folderDeleteConfirmBtn');
        if (confirmBtn) confirmBtn.addEventListener('click', handleDeleteConfirmClick);
    }
    function bindEvents() {
        document.addEventListener('click', handleDocumentClick);
        document.addEventListener('input', handleDocumentInput);
        document.addEventListener('keydown', handlePopoverKeydown, true);
        window.addEventListener('scroll', handleViewportScroll, true);
        window.addEventListener('resize', handleViewportResize);
        if (window.visualViewport && window.visualViewport.addEventListener) {
            window.visualViewport.addEventListener('resize', handleViewportResize);
        }
        document.addEventListener('auth:login', function () {
            refreshFromServer();
        });
        window.addEventListener('pageshow', function (event) {
            if (event.persisted && isLoggedIn()) refreshFromServer();
        });
        bindFavoritesPageEvents();
    }

    /* ------------------------------------------------------------ boot */

    function init() {
        if (!document.querySelector('[data-favorite-filename]') && !byId('favoritesPage')) return;
        readFoldersFromPage();
        seedFavoritesFromDom();
        normalizeFolderAssignments();
        bindEvents();
        if (hasFavoritesPage()) {
            activeFolderTab = 'all';
            normalizeActiveTab();
            hideDeleteConfirm(false);
            renderFolders();
        } else {
            paintAll();
        }
    }

    /* The script is loaded at the end of the body; this also works if it is
       ever moved into the head. */
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
    else init();
})();
