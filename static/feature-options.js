/* Video feature switches shared by the upload, YouTube import and Edit Video
   forms. Any AI feature (or the upload-time auto-process option) requires the
   subtitle feature; unchecking subtitles clears those dependent options.
   Sections marked with data-feature-show / data-feature-show-any are hidden
   when their feature is disabled, both in the upload forms and in Edit Video. */
(function () {
    'use strict';

    function boxes(form, name) {
        return Array.prototype.slice.call(form.querySelectorAll('input[type="checkbox"][name="' + name + '"]'));
    }
    function isChecked(form, name) {
        return boxes(form, name).some(function (box) { return box.checked; });
    }
    function setChecked(form, name, value) {
        boxes(form, name).forEach(function (box) { box.checked = !!value; });
    }
    function featureState(form) {
        return {
            subtitles: isChecked(form, 'featureSubtitles'),
            summary: isChecked(form, 'featureAISummary'),
            tags: isChecked(form, 'featureAITags'),
            ask: isChecked(form, 'featureAIAsk')
        };
    }
    function applyVisibility(form) {
        var state = featureState(form);
        Array.prototype.forEach.call(document.querySelectorAll('[data-feature-show]'), function (el) {
            var show = !!state[el.getAttribute('data-feature-show')];
            el.hidden = !show;
            el.classList.toggle('is-feature-hidden', !show);
        });
        Array.prototype.forEach.call(document.querySelectorAll('[data-feature-show-any]'), function (el) {
            var show = String(el.getAttribute('data-feature-show-any') || '').split(/\s+/).some(function (key) {
                return !!state[key];
            });
            el.hidden = !show;
            el.classList.toggle('is-feature-hidden', !show);
        });
    }
    function sync(form, changedName) {
        var subtitles = boxes(form, 'featureSubtitles')[0];
        if (!subtitles) return;
        if (changedName === 'featureSubtitles' && !subtitles.checked) {
            setChecked(form, 'featureAISummary', false);
            setChecked(form, 'featureAITags', false);
            setChecked(form, 'featureAIAsk', false);
            setChecked(form, 'autoProcess', false);
        }
        var needsSubtitles = isChecked(form, 'featureAISummary') || isChecked(form, 'featureAITags')
            || isChecked(form, 'featureAIAsk') || isChecked(form, 'autoProcess');
        if (needsSubtitles) subtitles.checked = true;
        applyVisibility(form);
    }

    var forms = Array.prototype.slice.call(document.querySelectorAll('[data-feature-form]'));
    forms.forEach(function (form) {
        var all = form.querySelectorAll('input[type="checkbox"][name="featureSubtitles"], ' +
            'input[type="checkbox"][name="featureAISummary"], input[type="checkbox"][name="featureAITags"], ' +
            'input[type="checkbox"][name="featureAIAsk"], input[type="checkbox"][name="autoProcess"]');
        Array.prototype.forEach.call(all, function (box) {
            box.addEventListener('change', function () { sync(form, box.name); });
        });
        // Repair an inconsistent server state (AI/auto without subtitles) on load.
        if ((isChecked(form, 'featureAISummary') || isChecked(form, 'featureAITags')
                || isChecked(form, 'featureAIAsk') || isChecked(form, 'autoProcess'))
                && boxes(form, 'featureSubtitles')[0]) {
            boxes(form, 'featureSubtitles')[0].checked = true;
        }
        applyVisibility(form);
    });
})();
