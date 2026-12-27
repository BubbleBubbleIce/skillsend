// Runs before the stylesheet/first paint so a saved theme never flashes.
(function () {
  try {
    var saved = localStorage.getItem('skillsend-theme');
    var prefersDark =
      window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
    document.documentElement.dataset.theme =
      saved === 'dark' || (saved !== 'light' && prefersDark) ? 'dark' : 'light';
  } catch (error) {
    document.documentElement.dataset.theme = 'light';
  }
})();
