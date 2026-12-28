/* Shared helpers for every page: toast auto-dismiss + image lightbox. */

document.addEventListener('DOMContentLoaded', function () {
    document.querySelectorAll('.toast').forEach(function (toast) {
        setTimeout(function () { toast.classList.add('hide'); }, 4500);
    });

    var lightbox = document.getElementById('lightbox');
    if (lightbox) {
        var lightboxImg = lightbox.querySelector('img');
        window.openLightbox = function (src) {
            lightboxImg.src = src;
            lightbox.hidden = false;
        };
        lightbox.addEventListener('click', function () {
            lightbox.hidden = true;
            lightboxImg.src = '';
        });
        document.addEventListener('keydown', function (event) {
            if (event.key === 'Escape') {
                lightbox.hidden = true;
            }
        });
    }
});
