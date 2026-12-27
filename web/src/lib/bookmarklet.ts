// The "Save to KeepIt" bookmark. It opens <origin>/clip and hands it the page as the user sees it.

export const CLIP_LIMIT = 20 * 1024 * 1024;

export function bookmarkletSource(origin: string, key: string): string {
  const o = JSON.stringify(origin);
  return `(function(){var o=${o},u=location.href,t=document.title,` +
    `w=window.open(o+'/clip#u='+encodeURIComponent(u)+'&t='+encodeURIComponent(t.slice(0,300)),'keepit','width=440,height=420');` +
    `if(!w){alert('KeepIt could not open its window. Allow pop-ups for this site, then click Save to KeepIt again.');return}` +
    `function h(e){if(e.origin!==o||e.source!==w||!e.data||e.data.keepit!=='ready')return;removeEventListener('message',h);` +
    `w.postMessage({keepit:1,key:${JSON.stringify(key)},url:u,title:t,html:document.documentElement.outerHTML},o)}` +
    `addEventListener('message',h)})();`;
}

export function bookmarklet(origin: string, key: string): string {
  return 'javascript:' + encodeURIComponent(bookmarkletSource(origin, key));
}
