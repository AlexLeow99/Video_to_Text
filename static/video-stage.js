/* VideoStage keeps one stable `video` facade while the actual playback element
   can be swapped for an already-buffered <video>. The player controls, mini
   player, danmaku engine and advanced studio talk to this facade instead of a
   fixed DOM node, so a quality change can hand over to a new element at the
   same timestamp without reloading the player or pausing the old stream. */
(function () {
    'use strict';
    var current = document.getElementById('video');
    if (!current) return;
    var canSwap = typeof Proxy === 'function';
    var listeners = [];

    function normalizeOptions(options) {
        if (typeof options === 'boolean') return { capture: options };
        return options || {};
    }
    function captureOf(options) {
        return typeof options === 'boolean' ? options : !!(options && options.capture);
    }
    function listenerIndex(type, listener, options) {
        var capture = captureOf(options);
        for (var i = 0; i < listeners.length; i++) {
            var entry = listeners[i];
            if (entry.type === type && entry.listener === listener && entry.capture === capture) return i;
        }
        return -1;
    }
    function addEventListener(type, listener, options) {
        if (!listener) return;
        var opts = normalizeOptions(options);
        if (opts.signal && opts.signal.aborted) return;
        if (listenerIndex(type, listener, opts) >= 0) return;
        var entry = {
            type: type,
            listener: listener,
            options: opts,
            capture: !!opts.capture,
            wrapped: null,
            attachedTo: current
        };
        if (opts.once) {
            entry.wrapped = function (event) {
                removeEventListener(type, listener, opts);
                if (typeof listener === 'function') listener.call(this, event);
                else if (listener && typeof listener.handleEvent === 'function') listener.handleEvent(event);
            };
        } else {
            entry.wrapped = listener;
        }
        listeners.push(entry);
        try { current.addEventListener(type, entry.wrapped, opts); } catch (err) {}
    }
    function removeEventListener(type, listener, options) {
        var index = listenerIndex(type, listener, options);
        if (index < 0) return;
        var entry = listeners[index];
        listeners.splice(index, 1);
        try { (entry.attachedTo || current).removeEventListener(entry.type, entry.wrapped, entry.options); } catch (err) {}
    }
    function bind(target, prop) {
        var value = target[prop];
        if (typeof value === 'function') return value.bind(target);
        return value;
    }

    var proxy = current;
    if (canSwap) {
        proxy = new Proxy({}, {
            get: function (_, prop) {
                if (prop === 'addEventListener') return addEventListener;
                if (prop === 'removeEventListener') return removeEventListener;
                if (prop === 'isVideoStage') return true;
                return bind(current, prop);
            },
            set: function (_, prop, value) {
                current[prop] = value;
                return true;
            },
            has: function (_, prop) { return prop in current; },
            getPrototypeOf: function () { return Object.getPrototypeOf(current); }
        });
    }

    /* A detached loader copies the current video's presentation attributes
       (poster, playsinline, class, style, ...) so it can take over the exact
       slot without any style jump. It stays muted while buffering. */
    function createLoader(src) {
        var loader = document.createElement('video');
        Array.prototype.forEach.call(current.attributes, function (attr) {
            if (attr.name === 'id' || attr.name === 'src' || attr.name === 'preload' || attr.name === 'autoplay' || attr.name === 'controls') return;
            try { loader.setAttribute(attr.name, attr.value); } catch (err) {}
        });
        loader.preload = 'auto';
        loader.defaultMuted = true;
        loader.muted = true;
        loader.playsInline = true;
        try { loader.setAttribute('playsinline', ''); } catch (err) {}
        if (src) loader.src = src;
        return loader;
    }

    /* Put an already-buffered, already-playing/paused <video> into the active
       slot. Registered listeners move with it; late events from the old
       element are disconnected first so they can never drive the controls. */
    function adopt(next) {
        if (!canSwap || !next || next === current) return false;
        if (!current.parentNode || !current.parentNode.contains(current)) return false;
        var previous = current;
        var tracks = previous.querySelectorAll('track');
        Array.prototype.forEach.call(tracks, function (track) {
            try { next.appendChild(track); } catch (err) {}
        });
        listeners.forEach(function (entry) {
            try { previous.removeEventListener(entry.type, entry.wrapped, entry.options); } catch (err) {}
            try { next.addEventListener(entry.type, entry.wrapped, entry.options); } catch (err) {}
            entry.attachedTo = next;
        });
        next.id = 'video';
        previous.removeAttribute('id');
        previous.parentNode.insertBefore(next, previous);
        current = next;
        try { previous.pause(); } catch (err) {}
        if (previous.parentNode) previous.parentNode.removeChild(previous);
        try { previous.removeAttribute('src'); previous.load(); } catch (err) {}
        try {
            document.dispatchEvent(new CustomEvent('video:stagechange', {
                detail: { previous: previous, current: next }
            }));
        } catch (err) {}
        return true;
    }

    window.VideoStage = {
        supported: canSwap,
        video: proxy,
        current: function () { return current; },
        createLoader: createLoader,
        adopt: adopt
    };
})();
