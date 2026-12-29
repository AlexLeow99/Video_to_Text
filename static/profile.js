/* Profile center: profile editing, password change and offline avatar cropping. */
(function () {
    'use strict';

    var shell = document.getElementById('profileShell');
    if (!shell) return;
    var username = shell.dataset.username || '';
    var AVATAR_MAX_BYTES = 20 * 1024 * 1024;
    var AVATAR_MAX_PIXELS = 60000000;
    var CROP_OUTPUT_SIZE = 512;

    function T(key) { return window.T ? window.T(key) : key; }

    function setStatus(el, text, kind) {
        if (!el) return;
        el.textContent = text || '';
        el.classList.remove('is-success', 'is-error');
        if (kind === 'success' || kind === 'error') el.classList.add('is-' + kind);
    }

    function setBusy(button, busy, busyText) {
        if (!button) return;
        if (busy) {
            if (!button.dataset.idleText) button.dataset.idleText = button.textContent;
            button.disabled = true;
            button.textContent = busyText;
        } else {
            button.disabled = false;
            if (button.dataset.idleText) {
                button.textContent = button.dataset.idleText;
                delete button.dataset.idleText;
            }
        }
    }

    async function api(url, options) {
        var response;
        try {
            response = await fetch(url, options);
        } catch (err) {
            throw new Error(T('profile.network_error'));
        }
        var data = null;
        try { data = await response.json(); } catch (err) {}
        if (!response.ok) {
            var requestError = new Error((data && data.error) || T('profile.network_error'));
            requestError.status = response.status;
            throw requestError;
        }
        if (!data) throw new Error(T('profile.network_error'));
        return data;
    }

    /* ---------------------------------------------------------- avatar */
    var profileHero = document.getElementById('profileHero');
    var profileAvatar = document.getElementById('profileAvatar');
    var avatarInput = document.getElementById('avatarInput');
    var avatarStatus = document.getElementById('avatarStatus');
    var avatarRemoveBtn = document.getElementById('avatarRemoveBtn');
    var avatarModal = document.getElementById('avatarModal');
    var cropCanvas = document.getElementById('cropCanvas');
    var cropZoom = document.getElementById('cropZoom');
    var cropReset = document.getElementById('cropReset');
    var cropApply = document.getElementById('cropApply');
    var cropStatus = document.getElementById('cropStatus');
    var avatarBusy = false;
    var cropImage = null;
    var cropObjectURL = null;
    var cropSaving = false;
    var cropDragging = false;
    var cropLastX = 0;
    var cropLastY = 0;
    var cropPointerId = null;
    var avatarModalReturnFocus = null;
    var cropState = { zoom: 1, x: 0, y: 0 };

    function pickAvatar() {
        if (avatarBusy) return;
        avatarInput.click();
    }

    [document.getElementById('avatarPickBtn'), document.getElementById('avatarPickIcon'), profileAvatar].forEach(function (el) {
        if (el) el.addEventListener('click', pickAvatar);
    });

    function dimsForCrop() {
        if (!cropImage) return { w: 1, h: 1 };
        var aspect = cropImage.naturalWidth / cropImage.naturalHeight;
        var baseW = aspect >= 1 ? aspect : 1;
        var baseH = aspect >= 1 ? 1 : 1 / aspect;
        return { w: baseW * cropState.zoom, h: baseH * cropState.zoom };
    }

    function clampCrop() {
        var dims = dimsForCrop();
        var maxX = Math.max(0, (dims.w - 1) / 2);
        var maxY = Math.max(0, (dims.h - 1) / 2);
        cropState.x = Math.max(-maxX, Math.min(maxX, cropState.x));
        cropState.y = Math.max(-maxY, Math.min(maxY, cropState.y));
    }

    function drawCrop(ctx, size) {
        var dims = dimsForCrop();
        ctx.save();
        ctx.setTransform(1, 0, 0, 1, 0, 0);
        ctx.clearRect(0, 0, size, size);
        ctx.setTransform(size, 0, 0, size, 0, 0);
        ctx.imageSmoothingEnabled = true;
        ctx.imageSmoothingQuality = 'high';
        ctx.drawImage(cropImage, 0.5 + cropState.x - dims.w / 2, 0.5 + cropState.y - dims.h / 2, dims.w, dims.h);
        ctx.restore();
    }

    function renderCrop() {
        if (!cropImage) return;
        clampCrop();
        var ctx = cropCanvas.getContext('2d');
        if (!ctx) {
            setStatus(cropStatus, T('profile.avatar_unreadable'), 'error');
            return;
        }
        drawCrop(ctx, cropCanvas.width);
    }

    function resetCrop() {
        cropState.zoom = 1;
        cropState.x = 0;
        cropState.y = 0;
        cropZoom.value = '1';
        renderCrop();
    }

    function releaseCropImage() {
        if (cropObjectURL) {
            URL.revokeObjectURL(cropObjectURL);
            cropObjectURL = null;
        }
        cropImage = null;
        cropDragging = false;
        cropPointerId = null;
    }

    function allowedAvatarFile(file) {
        if (!file) return false;
        var type = String(file.type || '').toLowerCase();
        if (type) {
            return ['image/png', 'image/jpeg', 'image/jpg', 'image/webp', 'image/gif', 'image/bmp'].indexOf(type) >= 0;
        }
        return /\.(png|jpe?g|webp|gif|bmp)$/i.test(file.name || '');
    }

    function openAvatarModal(image, objectURL) {
        cropImage = image;
        cropObjectURL = objectURL;
        avatarModalReturnFocus = document.activeElement;
        resetCrop();
        setStatus(cropStatus, '', '');
        avatarModal.hidden = false;
        document.body.classList.add('profile-modal-open');
        cropCanvas.focus({ preventScroll: true });
    }

    function closeAvatarModal(force) {
        if (cropSaving && !force) return;
        if (avatarModal.hidden) return;
        avatarModal.hidden = true;
        document.body.classList.remove('profile-modal-open');
        setStatus(cropStatus, '', '');
        releaseCropImage();
        if (avatarModalReturnFocus && document.contains(avatarModalReturnFocus)) {
            avatarModalReturnFocus.focus({ preventScroll: true });
        }
        avatarModalReturnFocus = null;
    }

    function chooseAvatarFile(file) {
        if (!file) return;
        setStatus(avatarStatus, '', '');
        if (file.size > AVATAR_MAX_BYTES) {
            setStatus(avatarStatus, T('profile.avatar_too_large'), 'error');
            return;
        }
        if (!allowedAvatarFile(file)) {
            setStatus(avatarStatus, T('profile.avatar_unsupported'), 'error');
            return;
        }
        setStatus(avatarStatus, T('profile.crop_opening'), '');
        var objectURL = URL.createObjectURL(file);
        var image = new Image();
        image.onload = function () {
            if (!image.naturalWidth || !image.naturalHeight || image.naturalWidth * image.naturalHeight > AVATAR_MAX_PIXELS) {
                URL.revokeObjectURL(objectURL);
                setStatus(avatarStatus, T('profile.avatar_unreadable'), 'error');
                return;
            }
            setStatus(avatarStatus, '', '');
            openAvatarModal(image, objectURL);
        };
        image.onerror = function () {
            URL.revokeObjectURL(objectURL);
            setStatus(avatarStatus, T('profile.avatar_unreadable'), 'error');
        };
        image.src = objectURL;
    }

    avatarInput.addEventListener('change', function () {
        var file = avatarInput.files && avatarInput.files[0];
        avatarInput.value = '';
        chooseAvatarFile(file);
    });

    var dragDepth = 0;
    function hasDraggedFiles(event) {
        if (!event.dataTransfer) return false;
        var types = event.dataTransfer.types || [];
        for (var i = 0; i < types.length; i++) {
            if (types[i] === 'Files') return true;
        }
        return false;
    }
    function clearDragState() {
        dragDepth = 0;
        profileHero.classList.remove('drag-over');
    }
    profileHero.addEventListener('dragenter', function (event) {
        if (!hasDraggedFiles(event) || !avatarModal.hidden) return;
        event.preventDefault();
        dragDepth += 1;
        profileHero.classList.add('drag-over');
    });
    profileHero.addEventListener('dragover', function (event) {
        if (!hasDraggedFiles(event) || !avatarModal.hidden) return;
        event.preventDefault();
        event.dataTransfer.dropEffect = 'copy';
    });
    profileHero.addEventListener('dragleave', function (event) {
        if (!hasDraggedFiles(event)) return;
        dragDepth = Math.max(0, dragDepth - 1);
        if (dragDepth === 0) profileHero.classList.remove('drag-over');
    });
    profileHero.addEventListener('drop', function (event) {
        if (!hasDraggedFiles(event)) return;
        event.preventDefault();
        clearDragState();
        if (!avatarModal.hidden) return;
        var files = event.dataTransfer.files;
        if (!files || files.length !== 1) {
            setStatus(avatarStatus, T('profile.choose_image'), 'error');
            return;
        }
        chooseAvatarFile(files[0]);
    });
    window.addEventListener('blur', clearDragState);
    // The header avatar is a drop target on every signed-in page; on the
    // profile page it routes into this same crop dialog.
    window.profileAvatarDropHandler = function (file) {
        clearDragState();
        if (!avatarModal.hidden) return false;
        if (!file) {
            setStatus(avatarStatus, T('profile.choose_image'), 'error');
            return false;
        }
        chooseAvatarFile(file);
        return true;
    };

    cropCanvas.addEventListener('pointerdown', function (event) {
        if (!cropImage || cropSaving || (event.pointerType === 'mouse' && event.button !== 0)) return;
        event.preventDefault();
        cropDragging = true;
        cropPointerId = event.pointerId;
        cropLastX = event.clientX;
        cropLastY = event.clientY;
        if (cropCanvas.setPointerCapture) {
            try { cropCanvas.setPointerCapture(event.pointerId); } catch (err) {}
        }
        cropCanvas.focus({ preventScroll: true });
    });
    cropCanvas.addEventListener('pointermove', function (event) {
        if (!cropDragging || event.pointerId !== cropPointerId || !cropImage) return;
        var rect = cropCanvas.getBoundingClientRect();
        if (!rect.width) return;
        cropState.x += (event.clientX - cropLastX) / rect.width;
        cropState.y += (event.clientY - cropLastY) / rect.height;
        cropLastX = event.clientX;
        cropLastY = event.clientY;
        renderCrop();
    });
    function endCropDrag(event) {
        if (!cropDragging || (event && cropPointerId !== null && event.pointerId !== cropPointerId)) return;
        cropDragging = false;
        if (cropCanvas.releasePointerCapture && cropPointerId !== null) {
            try { cropCanvas.releasePointerCapture(cropPointerId); } catch (err) {}
        }
        cropPointerId = null;
    }
    cropCanvas.addEventListener('pointerup', endCropDrag);
    cropCanvas.addEventListener('pointercancel', endCropDrag);
    cropCanvas.addEventListener('lostpointercapture', function () { cropDragging = false; cropPointerId = null; });
    cropCanvas.addEventListener('keydown', function (event) {
        if (!cropImage || cropSaving) return;
        var step = event.shiftKey ? 0.08 : 0.025;
        var handled = true;
        if (event.key === 'ArrowLeft') cropState.x -= step;
        else if (event.key === 'ArrowRight') cropState.x += step;
        else if (event.key === 'ArrowUp') cropState.y -= step;
        else if (event.key === 'ArrowDown') cropState.y += step;
        else handled = false;
        if (handled) {
            event.preventDefault();
            renderCrop();
        }
    });
    cropZoom.addEventListener('input', function () {
        var zoom = parseFloat(cropZoom.value);
        if (!isFinite(zoom)) zoom = 1;
        cropState.zoom = Math.max(1, Math.min(3, zoom));
        renderCrop();
    });
    cropReset.addEventListener('click', resetCrop);

    document.querySelectorAll('[data-avatar-cancel]').forEach(function (el) {
        el.addEventListener('click', function () { closeAvatarModal(false); });
    });

    document.addEventListener('keydown', function (event) {
        if (avatarModal.hidden) return;
        if (event.key === 'Escape') {
            event.preventDefault();
            closeAvatarModal(false);
            return;
        }
        if (event.key !== 'Tab') return;
        var focusable = Array.prototype.slice.call(
            avatarModal.querySelectorAll('button:not([disabled]), input:not([disabled]), [tabindex="0"]')
        ).filter(function (el) { return el.getClientRects().length > 0; });
        if (!focusable.length) return;
        var first = focusable[0];
        var last = focusable[focusable.length - 1];
        if (event.shiftKey && (document.activeElement === first || !avatarModal.contains(document.activeElement))) {
            event.preventDefault();
            last.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
            event.preventDefault();
            first.focus();
        }
    });

    function applyAvatar(avatarURL, hasCustom) {
        var existingBase = (profileAvatar.getAttribute('src') || '').split('?')[0];
        profileAvatar.src = avatarURL;
        document.querySelectorAll('img.avatar').forEach(function (img) {
            if ((img.getAttribute('src') || '').split('?')[0] === existingBase) img.src = avatarURL;
        });
        avatarRemoveBtn.hidden = !hasCustom;
    }

    cropApply.addEventListener('click', async function () {
        if (!cropImage || cropSaving) return;
        cropSaving = true;
        setStatus(cropStatus, T('profile.saving_avatar'), '');
        setBusy(cropApply, true, T('profile.saving_avatar'));
        try {
            var output = document.createElement('canvas');
            output.width = CROP_OUTPUT_SIZE;
            output.height = CROP_OUTPUT_SIZE;
            var ctx = output.getContext('2d');
            if (!ctx) throw new Error(T('profile.avatar_unreadable'));
            renderCrop();
            drawCrop(ctx, CROP_OUTPUT_SIZE);
            var blob = await new Promise(function (resolve) { output.toBlob(resolve, 'image/png'); });
            if (!blob) throw new Error(T('profile.avatar_failed'));
            var form = new FormData();
            form.append('avatar', blob, 'avatar.png');
            var data = await api('/api/profile/avatar', { method: 'POST', body: form });
            applyAvatar(data.avatar_url, data.has_custom);
            cropSaving = false;
            setBusy(cropApply, false);
            closeAvatarModal(true);
            setStatus(avatarStatus, T('profile.avatar_saved'), 'success');
        } catch (err) {
            setStatus(cropStatus, err.message || T('profile.avatar_failed'), 'error');
        } finally {
            cropSaving = false;
            setBusy(cropApply, false);
        }
    });

    avatarRemoveBtn.addEventListener('click', async function () {
        if (avatarBusy) return;
        if (!window.confirm(T('profile.avatar_remove_confirm'))) return;
        avatarBusy = true;
        avatarRemoveBtn.disabled = true;
        setStatus(avatarStatus, '', '');
        try {
            var data = await api('/api/profile/avatar', { method: 'DELETE' });
            applyAvatar(data.avatar_url, data.has_custom);
            setStatus(avatarStatus, T('profile.avatar_removed'), 'success');
        } catch (err) {
            setStatus(avatarStatus, err.message || T('profile.avatar_remove_failed'), 'error');
        } finally {
            avatarBusy = false;
            avatarRemoveBtn.disabled = false;
        }
    });

    /* ------------------------------------------------------ profile form */
    var profileForm = document.getElementById('profileForm');
    var displayNameInput = document.getElementById('displayName');
    var emailInput = document.getElementById('email');
    var bioInput = document.getElementById('bio');
    var bioCount = document.getElementById('bioCount');
    var profileStatus = document.getElementById('profileStatus');
    var saveProfileBtn = document.getElementById('saveProfileBtn');
    var profileName = document.getElementById('profileName');
    var profileBio = document.getElementById('profileBio');
    var profileEmailMeta = document.getElementById('profileEmailMeta');
    var profileEmailText = document.getElementById('profileEmailText');
    var profileSaving = false;

    function updateBioCount() {
        if (!bioCount || !bioInput) return;
        bioCount.textContent = Array.from(bioInput.value).length + ' / 180';
    }
    bioInput.addEventListener('input', updateBioCount);
    updateBioCount();

    profileForm.addEventListener('submit', async function (event) {
        event.preventDefault();
        if (profileSaving) return;
        var displayName = displayNameInput.value.trim();
        var email = emailInput.value.trim();
        var bio = bioInput.value.replace(/\r\n/g, '\n').trim();
        if (Array.from(displayName).length > 40) {
            setStatus(profileStatus, T('profile.invalid_display_name'), 'error');
            displayNameInput.focus();
            return;
        }
        if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) {
            setStatus(profileStatus, T('profile.invalid_email'), 'error');
            emailInput.focus();
            return;
        }
        if (Array.from(bio).length > 180) {
            setStatus(profileStatus, T('profile.invalid_bio'), 'error');
            bioInput.focus();
            return;
        }
        profileSaving = true;
        setStatus(profileStatus, '', '');
        setBusy(saveProfileBtn, true, T('profile.saving'));
        try {
            var data = await api('/api/profile', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ display_name: displayName, email: email, bio: bio })
            });
            displayNameInput.value = data.display_name;
            emailInput.value = data.email;
            bioInput.value = data.bio;
            profileName.textContent = data.display_name || username;
            profileBio.textContent = data.bio || T('profile.bio_empty');
            profileBio.classList.toggle('is-empty', !data.bio);
            profileEmailText.textContent = data.email;
            profileEmailMeta.hidden = !data.email;
            updateBioCount();
            setStatus(profileStatus, T('profile.saved'), 'success');
        } catch (err) {
            setStatus(profileStatus, err.message || T('profile.save_failed'), 'error');
        } finally {
            profileSaving = false;
            setBusy(saveProfileBtn, false);
        }
    });

    /* ---------------------------------------------------- password form */
    var passwordForm = document.getElementById('passwordForm');
    var currentPassword = document.getElementById('currentPassword');
    var newPassword = document.getElementById('newPassword');
    var confirmPassword = document.getElementById('confirmPassword');
    var passwordStatus = document.getElementById('passwordStatus');
    var changePasswordBtn = document.getElementById('changePasswordBtn');
    var passwordSaving = false;

    passwordForm.addEventListener('submit', async function (event) {
        event.preventDefault();
        if (passwordSaving) return;
        var current = currentPassword.value;
        var next = newPassword.value;
        var confirm = confirmPassword.value;
        var nextLength = Array.from(next).length;
        if (!current || !next || !confirm) {
            setStatus(passwordStatus, T('profile.password_required'), 'error');
            (!current ? currentPassword : !next ? newPassword : confirmPassword).focus();
            return;
        }
        if (nextLength < 8) {
            setStatus(passwordStatus, T('profile.password_too_short'), 'error');
            newPassword.focus();
            return;
        }
        if (nextLength > 128) {
            setStatus(passwordStatus, T('profile.password_too_long'), 'error');
            newPassword.focus();
            return;
        }
        if (next !== confirm) {
            setStatus(passwordStatus, T('profile.password_mismatch'), 'error');
            confirmPassword.focus();
            return;
        }
        if (next === current) {
            setStatus(passwordStatus, T('profile.password_same'), 'error');
            newPassword.focus();
            return;
        }
        passwordSaving = true;
        setStatus(passwordStatus, '', '');
        setBusy(changePasswordBtn, true, T('profile.saving'));
        try {
            await api('/api/profile/password', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ current_password: current, new_password: next, confirm_password: confirm })
            });
            passwordForm.reset();
            setStatus(passwordStatus, T('profile.password_saved'), 'success');
        } catch (err) {
            setStatus(passwordStatus, err.message || T('profile.password_failed'), 'error');
        } finally {
            passwordSaving = false;
            setBusy(changePasswordBtn, false);
        }
    });

    /* ---------------------------------------------------- quick-action dialogs */
    var profileDialogs = {
        profile: document.getElementById('profileEditModal'),
        password: document.getElementById('passwordModal')
    };
    var openProfileDialog = null;
    var profileDialogReturnFocus = null;

    function closeProfileDialog(restoreFocus) {
        if (!openProfileDialog) return;
        var modal = openProfileDialog;
        openProfileDialog = null;
        modal.hidden = true;
        if (!avatarModal || avatarModal.hidden) document.body.classList.remove('profile-modal-open');
        var target = profileDialogReturnFocus;
        profileDialogReturnFocus = null;
        if (restoreFocus && target && document.contains(target) && target.focus) {
            target.focus({ preventScroll: true });
        }
    }

    function openProfileDialogByName(name, trigger) {
        var modal = profileDialogs[name];
        if (!modal) return;
        if (avatarModal && !avatarModal.hidden) return;
        if (openProfileDialog) closeProfileDialog(false);
        profileDialogReturnFocus = trigger || document.activeElement || null;
        openProfileDialog = modal;
        if (name === 'profile') setStatus(profileStatus, '', '');
        else setStatus(passwordStatus, '', '');
        modal.hidden = false;
        document.body.classList.add('profile-modal-open');
        var first = modal.querySelector('input:not([readonly]):not([disabled]), textarea:not([disabled])')
            || modal.querySelector('button:not([disabled])');
        if (first) first.focus({ preventScroll: true });
    }

    document.querySelectorAll('[data-profile-dialog]').forEach(function (btn) {
        btn.addEventListener('click', function () {
            openProfileDialogByName(btn.getAttribute('data-profile-dialog'), btn);
        });
    });
    Object.keys(profileDialogs).forEach(function (name) {
        var modal = profileDialogs[name];
        if (!modal) return;
        modal.querySelectorAll('[data-profile-dialog-close]').forEach(function (el) {
            el.addEventListener('click', function () { closeProfileDialog(true); });
        });
    });
    document.addEventListener('keydown', function (event) {
        if (!openProfileDialog) return;
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            closeProfileDialog(true);
            return;
        }
        if (event.key !== 'Tab') return;
        var focusable = Array.prototype.slice.call(
            openProfileDialog.querySelectorAll('button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])')
        ).filter(function (el) { return el.getClientRects().length > 0; });
        if (!focusable.length) return;
        var first = focusable[0];
        var last = focusable[focusable.length - 1];
        if (event.shiftKey && (document.activeElement === first || !openProfileDialog.contains(document.activeElement))) {
            event.preventDefault();
            last.focus();
        } else if (!event.shiftKey && (document.activeElement === last || !openProfileDialog.contains(document.activeElement))) {
            event.preventDefault();
            first.focus();
        }
    });
})();
