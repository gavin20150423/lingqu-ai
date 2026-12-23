// Retire the old standalone shell without touching user artwork in IndexedDB.
self.addEventListener('install', event => event.waitUntil(self.skipWaiting()))
self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    const names = await caches.keys()
    await Promise.all(names.filter(name => name.startsWith('lingqu-image-playground-')).map(name => caches.delete(name)))
    await self.registration.unregister()
  })())
})
