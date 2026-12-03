// Anonymous, fixed Wikipedia search. This is not the account-scoped web proxy.
// No caller-supplied destination, headers, method or credentials are accepted.
function wikipediaSearch(query) {
  if (typeof query !== 'string' || !query.trim() || query.length > 120) {
    return Promise.reject(new Error('Enter a topic of 1–120 characters.'));
  }
  var params = new URLSearchParams({action:'query',format:'json',formatversion:'2',origin:'*',generator:'search',gsrsearch:query.trim(),gsrnamespace:'0',gsrlimit:'6',prop:'extracts',exintro:'1',explaintext:'1',exlimit:'6',exsentences:'5'});
  var controller = new AbortController();
  var timer = setTimeout(function(){controller.abort()}, 12000);
  return fetch('https://en.wikipedia.org/w/api.php?' + params.toString(), {
    method:'GET', credentials:'omit', referrerPolicy:'no-referrer', redirect:'error', signal:controller.signal
  }).then(async function(response) {
    if (!response.ok) throw new Error('Wikipedia is unavailable. Try again later.');
    // Read with a bound even when the upstream omits Content-Length.
    var reader=response.body.getReader(), chunks=[], size=0;
    try {
      while(true){var item=await reader.read();if(item.done)break;size+=item.value.byteLength;if(size>1048576){controller.abort();throw new Error('Wikipedia response is too large.')}chunks.push(item.value)}
    } finally {reader.releaseLock()}
    var bytes=new Uint8Array(size), offset=0;
    chunks.forEach(function(chunk){bytes.set(chunk,offset);offset+=chunk.byteLength});
    var data=JSON.parse(new TextDecoder().decode(bytes));
    if(data.error)throw new Error('Wikipedia could not complete this search.');
    return (data.query&&Array.isArray(data.query.pages)?data.query.pages:[])
      .filter(function(p){return typeof p.title==='string'&&Number.isSafeInteger(p.pageid)&&p.pageid>0})
      .sort(function(a,b){return (a.index||0)-(b.index||0)}).slice(0,6)
      .map(function(p){return {title:p.title.slice(0,500),pageid:p.pageid,extract:typeof p.extract==='string'?p.extract.slice(0,16000):''}});
  }).finally(function(){clearTimeout(timer)});
}
