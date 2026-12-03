"""Build curated fact cards and a separate Wikipedia reader."""
import runpy,json
from pathlib import Path
ROOT=Path(__file__).parent
kit=runpy.run_path(str(ROOT/'build.py'));build=kit['build'];apps=kit['APPS'];apps.clear()
N='https://www.nwf.org/Educational-Resources/Wildlife-Guide/Invertebrates/Octopuses'
B='https://www.bbcearth.com/factfiles/animals/insects-arachnids/butterfly'
V='https://science.nasa.gov/venus/venus-facts/'
S='https://spaceplace.nasa.gov/all-about-the-sun/en/'
O='https://oceanservice.noaa.gov/facts/howmanyoceans.html'
P='https://oceanservice.noaa.gov/facts/biggestocean.html'
facts=[
['Animals','🐙','How many hearts does an octopus have?','Three.','Two send blood to the gills; one supplies the rest of its body.',N],
['Animals','🐙','Does an octopus have bones?','No.','Its soft body can squeeze through small spaces, although its hard beak cannot.',N],
['Animals','🐙','Can an octopus taste with its arms?','Yes.','Its suckers are sensitive to both touch and taste.',N],
['Animals','🦋','Can butterflies taste with their feet?','Yes.','This helps them check plants before laying eggs.',B],
['Animals','🦋','How many legs does a butterfly have?','Six.','Like other insects, it has three pairs of jointed legs.',B],
['Animals','🦇','Is a bat a bird or a mammal?','A mammal.','Wings do not make an animal a bird. Bats belong to the mammal group.', 'https://www.nhm.ac.uk/discover/how-to-see-uk-bats-and-give-them-a-helping-hand.html'],
['Animals','🐧','Are penguins birds even though they cannot fly?','Yes.','Their wings are adapted for moving through water.', 'https://www.antarctica.gov.au/about-antarctica/animals/penguins/'],
['Space','☀','What is the nearest star to Earth?','The Sun.','It is a star, not a planet, and supplies Earth with light and heat.',S],
['Space','☀','Does sunlight reach Earth instantly?','No — it takes about 8 minutes and 20 seconds.','Even light needs time to cross the distance. Never look directly at the Sun.',S],
['Space','🪐','Which takes longer on Venus: one rotation or one orbit?','One rotation.','A spin relative to the stars takes about 243 Earth days; an orbit takes about 225. Sunrise to sunrise is a different measure.',V],
['Space','🪐','Is Venus hotter than Mercury?','Yes.','Its thick atmosphere traps heat, even though Mercury is nearer the Sun.',V],
['Space','✦','Is a light-year a unit of time or distance?','Distance.','It is the distance light travels in one year.', 'https://science.nasa.gov/exoplanets/what-is-a-light-year/'],
['Earth','🌊','Which ocean basin is largest?','The Pacific.','It is also the deepest ocean basin.',P],
['Earth','🌍','How much of Earth’s surface is covered by ocean?','About 71 percent.','That is a little more than seven tenths of the surface.',O],
['Earth','🌊','Are the named oceans completely separate?','No.','They are connected parts of one global ocean.',O],
['Earth','🌊','Is the Pacific or Atlantic ocean basin deeper?','The Pacific.','The Pacific is the deepest of the ocean basins.',P]]
(ROOT/'facts.json').write_text(json.dumps(facts,indent=2,ensure_ascii=False)+'\n')
# The full Fact Cards library uses the same offline content compiler.
from expanded import build_facts
apps.append(build_facts())
build('wiki-explorer','Wiki Explorer','Search Wikipedia, read a short introduction and follow a topic that catches your curiosity. For general readers and adults.','reference,learning,wikipedia','W','''<section class="card"><p class="note">Live Wikipedia content is not filtered for children. Searches use Mu’s web-fetch credits and require sign-in. Your query is sent to Wikimedia. Nothing is fetched until you search.</p><form id="search"><label for="query">What would you like to explore?</label><div class="row"><input id="query" type="search" maxlength="120" placeholder="For example, coral reefs" required><button id="submit" class="primary">Search</button></div></form><p id="status" role="status"></p><div id="results" class="grid"></div></section><section class="card" id="article" hidden><div id="readable"><h2 id="title" tabindex="-1"></h2><p id="extract"></p></div><div class="row"><button id="hear">Hear it</button><button id="save">Save for this visit</button><a id="original" target="_blank" rel="noopener noreferrer">Full article on Wikipedia</a></div><p class="note">Introduction from Wikipedia contributors, unmodified. <a href="https://creativecommons.org/licenses/by-sa/4.0/" target="_blank" rel="noopener noreferrer">CC BY-SA 4.0</a> and additional terms may apply. The full article links to its history and sources. Wikipedia is community-edited and can contain errors.</p></section><section class="card"><h2>Saved this visit</h2><div id="saved" class="row"></div><p class="note">This reading list clears when you close or reload the app. It is not saved to your account.</p></section>''','''const cache=new Map(),saved=new Map();let current=null,busy=false;function article(p){current=p;$('article').hidden=false;$('title').textContent=p.title;$('extract').textContent=p.extract||'No introduction is available. Open the full article to read more.';$('original').href='https://en.wikipedia.org/?curid='+encodeURIComponent(String(p.pageid));$('title').focus()}function results(pages){$('results').replaceChildren();pages.forEach(p=>button(p.title,()=>article(p),$('results')));$('status').textContent=pages.length?'Choose an article.':'No results. Try a different topic.'}async function search(q){if(busy)return;if(cache.has(q)){results(cache.get(q));return}busy=true;$('submit').disabled=true;$('article').hidden=true;$('results').replaceChildren();$('status').textContent='Searching Wikipedia…';try{if(!window.mu?.web?.fetch)throw Error('sdk');const params=new URLSearchParams({action:'query',format:'json',formatversion:'2',generator:'search',gsrsearch:q,gsrnamespace:'0',gsrlimit:'6',prop:'extracts',exintro:'1',explaintext:'1',exlimit:'6',exsentences:'5'});let r=await mu.web.fetch('https://en.wikipedia.org/w/api.php?'+params.toString());if(r.status!==200)throw Error('upstream');let data=JSON.parse(r.body);if(data.error)throw Error('api');let pages=(data.query?.pages||[]).filter(p=>typeof p.title==='string'&&Number.isInteger(p.pageid)).sort((a,b)=>(a.index||0)-(b.index||0));cache.set(q,pages);results(pages)}catch(e){$('status').textContent='Could not load Wikipedia. Check that you are signed in with credits, then try again. No automatic retries.'}finally{busy=false;$('submit').disabled=false}}$('search').onsubmit=e=>{e.preventDefault();let q=$('query').value.trim();if(q)search(q.slice(0,120))};$('hear').onclick=speakCurrent;$('save').onclick=()=>{if(!current)return;saved.set(current.pageid,current);$('saved').replaceChildren();saved.forEach(p=>button(p.title,()=>article(p),$('saved')))};''','''input[type=search]{font:inherit;min-width:0;flex:1;padding:12px;border:1px solid #bbc9bc;border-radius:12px}.grid button{text-align:left}#extract{white-space:pre-line}''')
# The Wiki app has explicit network access; do not retain the offline template footer.
for a in apps:
 if a['slug']=='wiki-explorer':
  a['html']=a['html'].replace('No ads, model calls or account data. Activities stay in this session.','No ads or model calls. Live searches use Mu’s web-fetch service; saved articles stay in this session.')
  (ROOT/(a['slug']+'.html')).write_text(a['html'])
(ROOT/'discovery-payload.json').write_text(json.dumps(apps))
print('Built Fact Cards and Wiki Explorer')
