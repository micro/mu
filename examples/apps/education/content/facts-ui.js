let cards=[],deck=[],at=0,reviewing=false;const marked=new Set();
function stopVoice(){window.speechSynthesis?.cancel()}
function draw(){stopVoice();$('answer').hidden=true;$('reveal').hidden=!deck.length;$('reveal').setAttribute('aria-expanded','false');$('status').textContent='';for(const id of ['next','back','hear'])$(id).disabled=!deck.length;
 if(!deck.length){$('position').textContent='No cards';$('question').textContent=reviewing?'No marked cards match these filters.':'No matching cards. Try another search.';$('picture').textContent='';$('category').textContent='';$('source').hidden=true;return}
 const c=cards[deck[at]];$('position').textContent=(at+1)+' / '+deck.length;$('category').textContent=c[0]+(c[6]?' · '+c[6]:'');$('picture').textContent=c[1];$('question').textContent=c[2];$('short').textContent=c[3];$('detail').textContent=c[4];$('source').href=c[5];$('source').hidden=false;$('again').textContent=marked.has(deck[at])?'Marked for practice':'Practise again';
}
function shuffle(a){for(let i=a.length-1;i>0;i--){const j=Math.floor(Math.random()*(i+1));[a[i],a[j]]=[a[j],a[i]]}}
function filter(){const topic=$('topic').value,sub=$('subtopic').value,q=$('search').value.trim().toLowerCase();deck=cards.map((_,i)=>i).filter(i=>(topic==='All topics'||cards[i][0]===topic)&&(sub==='All subjects'||cards[i][6]===sub)&&(!reviewing||marked.has(i))&&(!q||[cards[i][2],cards[i][3]].join(' ').toLowerCase().includes(q)));shuffle(deck);at=0;draw()}
function subjects(){const options=[...new Set(cards.filter(c=>$('topic').value==='All topics'||c[0]===$('topic').value).map(c=>c[6]||'Starter facts'))].sort();$('subtopic').replaceChildren();for(const value of ['All subjects',...options]){const o=document.createElement('option');o.value=value;o.textContent=value;$('subtopic').append(o)}$('subtopic').value='All subjects';filter()}
$('topic').onchange=subjects;$('subtopic').onchange=filter;$('search').oninput=filter;
$('review').onclick=()=>{reviewing=!reviewing;$('review').textContent=reviewing?'All cards':'Review marked cards';filter()};
$('shuffle').onclick=()=>{shuffle(deck);at=0;draw()};
$('reveal').onclick=()=>{$('answer').hidden=false;$('reveal').hidden=true;$('reveal').setAttribute('aria-expanded','true')};
$('again').onclick=()=>{if(!deck.length)return;marked.add(deck[at]);$('status').textContent='Marked for another look.';$('again').textContent='Marked for practice'};
$('known').onclick=()=>{marked.delete(deck[at]);$('status').textContent='Good discovering!';if(reviewing)filter()};
$('next').onclick=()=>{if(deck.length){at=(at+1)%deck.length;draw()}};$('back').onclick=()=>{if(deck.length){at=(at+deck.length-1)%deck.length;draw()}};
$('hear').onclick=()=>{if(!deck.length)return;const c=cards[deck[at]];say(c[2]+($('answer').hidden?'':' '+c[3]+' '+c[4]))};
async function init(){try{const bytes=Uint8Array.from(atob(packed),c=>c.charCodeAt(0));const stream=new Blob([bytes]).stream().pipeThrough(new DecompressionStream('gzip'));cards=JSON.parse(await new Response(stream).text());$('total').textContent=cards.length.toLocaleString()+' source-linked cards · '+new Set(cards.map(c=>c[0])).size+' categories';subjects()}catch(e){$('question').textContent='This browser could not open the fact library. Try an updated browser.';$('status').textContent='No network request or model call is needed.'}}
init();
