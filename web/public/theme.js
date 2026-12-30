// Sets light or dark before the page is drawn. 'system' follows the device.
(function () {
  var dark = matchMedia('(prefers-color-scheme: dark)');
  function apply() {
    var choice = '';
    try {
      choice = localStorage.getItem('keepit.theme') || '';
    } catch (e) {}
    var on = choice === 'dark' || (choice !== 'light' && dark.matches);
    document.documentElement.dataset.t = on ? 'dark' : '';
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.content = on ? '#151515' : '#f5f5f5';
  }
  dark.addEventListener('change', apply);
  window.keepitTheme = function (choice) {
    try {
      if (choice === 'system') localStorage.removeItem('keepit.theme');
      else localStorage.setItem('keepit.theme', choice);
    } catch (e) {}
    apply();
  };
  apply();
})();
