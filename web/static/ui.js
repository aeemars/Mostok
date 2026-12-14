// Stock Sentinel UI interactions (emil-design-eng principles)
(function () {
  // 1. Interruptible Toasts: pause auto-dismiss when tab is hidden
  document.querySelectorAll('.ss-toast').forEach(function (toast) {
    var remaining = 4500;
    var startedAt = Date.now();
    var timer = null;

    function dismiss() {
      toast.setAttribute('data-closing', 'true');
      setTimeout(function () {
        toast.remove();
      }, 400);
    }

    function schedule() {
      startedAt = Date.now();
      timer = setTimeout(dismiss, remaining);
    }

    document.addEventListener('visibilitychange', function () {
      if (document.hidden) {
        clearTimeout(timer);
        remaining = Math.max(0, remaining - (Date.now() - startedAt));
      } else if (!toast.hasAttribute('data-closing')) {
        schedule();
      }
    });

    toast.addEventListener('click', dismiss);
    schedule();
  });

  // 2. Hold-to-delete: requires 1.5s continuous press, snaps back in 200ms on release
  document.querySelectorAll('[data-hold-delete]').forEach(function (btn) {
    var holdTimer = null;
    var form = btn.closest('form');

    function startHold(e) {
      if (e.button && e.button !== 0) return;
      e.preventDefault();
      btn.classList.add('is-holding');
      holdTimer = setTimeout(function () {
        if (form) form.submit();
      }, 1500);
    }

    function cancelHold() {
      clearTimeout(holdTimer);
      btn.classList.remove('is-holding');
    }

    btn.addEventListener('pointerdown', startHold);
    btn.addEventListener('pointerup', cancelHold);
    btn.addEventListener('pointerleave', cancelHold);
    btn.addEventListener('pointercancel', cancelHold);
    btn.addEventListener('click', function (e) {
      e.preventDefault();
    });
  });

  // 3. Blur-masked async submit feedback
  document.querySelectorAll('form[data-async-feedback]').forEach(function (form) {
    form.addEventListener('submit', function () {
      var btn = form.querySelector('button[type="submit"]');
      if (btn) btn.classList.add('is-loading');
    });
  });
})();
