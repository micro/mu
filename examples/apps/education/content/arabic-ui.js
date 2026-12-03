let deck=[],index=0,quiz=false,showGuide=true,audio=null,generation=0;
const normal=s=>s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f\u064b-\u065f\u0670]/g,'');
function stop(){generation++;if(audio)audio.pause()}
function play(rate){
 stop();if(!deck.length)return;
 const segment=audioIndex[deck[index][1]],current=generation;
 if(!segment){$('voice-status').textContent='No audio is available for this entry.';return}
 const src=audioBase+segment[0];
 if(!audio||audio.src!==src)audio=new Audio(src);
 const player=audio;player.playbackRate=rate;player.preservesPitch=true;
 $('voice-status').textContent='Loading pronunciation…';
 const fail=()=>{if(current===generation)$('voice-status').textContent='Audio could not load. Check your connection and tap Listen to retry.'};
 const seek=()=>{if(current===generation){try{player.currentTime=segment[1]}catch(e){fail()}}};
 player.onloadedmetadata=seek;player.onerror=fail;
 player.onplaying=()=>{if(current===generation)$('voice-status').textContent='Playing Arabic pronunciation'};
 player.ontimeupdate=()=>{if(current===generation&&player.currentTime>=segment[2]){player.pause();$('voice-status').textContent='Tap Listen to hear it again.'}};
 player.onended=()=>{if(current===generation)$('voice-status').textContent='Tap Listen to hear it again.'};
 if(player.readyState>=1)seek();
 player.play().catch(fail);
}
function draw(){
 stop();$('choices').replaceChildren();$('feedback').textContent='';
 for(const id of ['listen','slow','previous','next'])$(id).disabled=!deck.length;
 $('position').textContent=deck.length?(index+1)+' / '+deck.length+' · '+deck[index][0]:'No matching entries';
 if(!deck.length){$('arabic').textContent='';$('translit').textContent='';$('meaning').textContent='Try another word or category.';$('meaning').hidden=false;$('note').textContent='';return}
 const c=deck[index];$('arabic').textContent=c[1];$('translit').textContent=c[2];$('translit').hidden=!showGuide;
 $('meaning').textContent=c[3];$('meaning').hidden=quiz;$('note').textContent=c[4];$('note').hidden=quiz;
 $('voice-status').textContent='Tap Listen for Arabic pronunciation';
 if(quiz){const alternatives=[...new Set(items.filter(i=>i[0]===c[0]&&i[3]!==c[3]).map(i=>i[3]))];shuffle(alternatives);const options=[c[3],...alternatives.slice(0,2)];shuffle(options);options.forEach(option=>button(option,()=>{if(option===c[3]){$('feedback').textContent='Yes — '+c[3];$('meaning').hidden=false;$('note').hidden=false}else $('feedback').textContent='Try again, or switch back to learning.'},$('choices')))}
}
function shuffle(a){for(let i=a.length-1;i>0;i--){const j=Math.floor(Math.random()*(i+1));[a[i],a[j]]=[a[j],a[i]]}}
function filter(){const q=normal($('search').value.trim());deck=items.filter(i=>($('topic').value==='All topics'||i[0]===$('topic').value)&&(!q||normal(i.slice(1,4).join(' ')).includes(q)));index=0;draw()}
$('topic').onchange=filter;$('search').oninput=filter;
$('shuffle').onclick=()=>{shuffle(deck);index=0;draw()};
$('next').onclick=()=>{if(deck.length){index=(index+1)%deck.length;draw()}};
$('previous').onclick=()=>{if(deck.length){index=(index+deck.length-1)%deck.length;draw()}};
$('mode').onclick=()=>{quiz=!quiz;$('mode').textContent=quiz?'Back to learning':'Practise meanings';draw()};
$('guide').onclick=()=>{showGuide=!showGuide;$('guide').textContent=showGuide?'Hide pronunciation guide':'Show pronunciation guide';$('translit').hidden=!showGuide};
$('listen').onclick=()=>play(1);$('slow').onclick=()=>play(.75);$('stop').onclick=()=>{stop();$('voice-status').textContent='Playback stopped.'};
document.addEventListener('visibilitychange',()=>{if(document.hidden)stop()});window.addEventListener('pagehide',stop);
$('total').textContent=items.length+' words and phrases · '+new Set(items.map(i=>i[0])).size+' categories';filter();
