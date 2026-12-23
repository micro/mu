function microURL(value) {
  let u;
  try { u = new URL(value); } catch { return null; }
  if (!['https:', 'http:'].includes(u.protocol) || u.username || u.password || u.port) return null;
  let id;
  if (u.hostname === 'youtu.be') id = u.pathname.match(/^\/([\w-]+)\/?$/)?.[1];
  if (['youtube.com','www.youtube.com','m.youtube.com','music.youtube.com'].includes(u.hostname)) {
    id = u.pathname === '/watch' ? u.searchParams.get('v') :
      u.pathname.match(/^\/(?:shorts|embed|live|v)\/([\w-]+)\/?$/)?.[1];
  }
  return id && /^[a-zA-Z0-9_-]{11}$/.test(id) ? 'https://micro.mu/video?id=' + id : null;
}

chrome.action.onClicked.addListener(tab => {
  const url = microURL(tab.url);
  if (url) return chrome.tabs.update(tab.id, {url});
  if (tab.id != null) {
    chrome.action.setBadgeText({tabId: tab.id, text: '?'});
    chrome.action.setTitle({tabId: tab.id, title: 'Open a YouTube video or right-click a video link'});
  }
});

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.create({
    id: 'micro-video', title: 'Watch in Micro', contexts: ['link'],
    targetUrlPatterns: ['*://*.youtube.com/watch?*','*://*.youtube.com/shorts/*',
      '*://*.youtube.com/live/*','*://*.youtube.com/embed/*','*://youtu.be/*']
  });
});

chrome.contextMenus.onClicked.addListener(info => {
  if (info.menuItemId !== 'micro-video') return;
  const url = microURL(info.linkUrl);
  if (url) return chrome.tabs.create({url});
});
