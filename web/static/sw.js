// Clicks on a notification come here, even once the page that showed it is
// gone. Clockwork itself brings the right page up; asking the browser for the
// window as well gets it in front, which Windows may not let Clockwork do.
self.addEventListener("install", function () { self.skipWaiting(); });
self.addEventListener("activate", function (e) { e.waitUntil(self.clients.claim()); });
self.addEventListener("notificationclick", function (e) {
  e.notification.close();
  var kind = (e.notification.data || {}).kind || "";
  e.waitUntil(self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(function (all) {
    var page = all.filter(function (c) { return new URL(c.url).pathname !== "/quick"; })[0];
    return page && page.focus();
  }).catch(function () {}).then(function () {
    return fetch("/reminders/open", { method: "POST", body: new URLSearchParams({ kind: kind }) });
  }).catch(function () {})); // Clockwork isn't running
});
