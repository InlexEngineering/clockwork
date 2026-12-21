// Apply the saved theme before the page paints, so there's no flash.
try {
  var t = localStorage.getItem("clockwork.theme");
  if (t === "light" || t === "dark") document.documentElement.setAttribute("data-theme", t);
} catch (e) {}
