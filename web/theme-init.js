// 启动时尽早应用上次使用的主题，避免先闪一下另一种配色；最终以 /api/config 返回为准。
(function () {
  try {
    var t = localStorage.getItem('usb-ai-agent-theme');
    if (t === 'light' || t === 'dark') document.documentElement.dataset.theme = t;
  } catch (_) {}
})();
