(function () {
  var key = 'titancert-verifier-theme';
  var theme = 'dark';
  try {
    var stored = window.localStorage.getItem(key);
    if (stored === 'high-contrast' || stored === 'dark') {
      theme = stored;
    }
  } catch (_) {
    theme = 'dark';
  }
  document.documentElement.dataset.theme = theme;
})();
