"""Compile source-linked, reproducible CC0 Wikidata fact cards; never run in app."""
import json,urllib.request,urllib.parse,time,random,re,sys
from pathlib import Path
ROOT=Path(__file__).parent
# Each branch is bounded before label lookup. Predicates are explicit per subject.
SPECS={
'Animals':[
('Conservation','?item wdt:P171+ wd:Q729; wdt:P141 ?value.', 'What conservation category is recorded for {name}?','Conservation categories describe extinction risk. This is a Wikidata snapshot, not a live assessment.'),
('Native range','?item wdt:P171+ wd:Q729; wdt:P183 ?value.', 'Where is {name} endemic?','Endemic means naturally found only in a particular region.'),
('Habitat','?item wdt:P171+ wd:Q729; wdt:P2974 ?value.', 'What habitat is recorded for {name}?','A habitat is the kind of environment where an organism lives.'),
('Scientific names','?item wdt:P171+ wd:Q729; wdt:P225 ?value.', 'What is the scientific name of {name}?','Scientific names help identify species across languages.'),
('Animal families','?item wdt:P171+ wd:Q729; wdt:P171 ?value.', 'Which parent group contains {name}?','In biological classification, a parent taxon is the next group above an organism or group.')],
'Earth':[
('Rivers','?item wdt:P31 wd:Q4022; wdt:P403 ?value.', 'Which river or body of water does {name} flow into?','The receiving body of water is called the mouth destination.'),
('Mountains','?item wdt:P31 wd:Q8502; wdt:P4552 ?value.', 'Which mountain range includes {name}?','Mountain ranges are groups of connected mountains.'),
('Lakes','?item wdt:P31 wd:Q23397; wdt:P17 ?value.', 'In which country is {name} located?','Some lakes span more than one country; this is one recorded location.'),
('Islands','?item wdt:P31 wd:Q23442; wdt:P361 ?value.', 'Which larger geographic group includes {name}?','Islands can be part of an archipelago or another geographical region.'),
('Volcanoes','?item wdt:P31 wd:Q8072; wdt:P17 ?value.', 'In which country is the volcano {name}?','A volcano is a place where material from inside Earth can reach the surface.'),
('Waterfalls','?item wdt:P31 wd:Q34038; wdt:P131 ?value.', 'Which administrative area contains {name}?','The linked source identifies the area and the waterfall.')],
'Space':[
('Constellations','?item wdt:P31 wd:Q523; wdt:P59 ?value.', 'In which constellation is {name} seen?','Constellations divide the sky as viewed from Earth; their stars need not be close together.'),
('Discoverers','?item wdt:P31 wd:Q3863; wdt:P61 ?value.', 'Who is credited with discovering the asteroid {name}?','A discovery can have multiple credited people or teams; this is one recorded credit.'),
('Galaxy types','?item wdt:P31 wd:Q318; wdt:P31 ?value. FILTER(?value != wd:Q318)', 'What type or classification is recorded for {name}?','Astronomers classify galaxies by their structure and other properties.'),
('Orbiting worlds','?item wdt:P31 wd:Q44559; wdt:P397 ?value.', 'What does the exoplanet {name} orbit?','An exoplanet is a planet outside our Solar System.'),
('Moons','?item wdt:P31 wd:Q2537; wdt:P397 ?value.', 'What does the moon {name} orbit?','A natural satellite or moon orbits another celestial body.'),
('Nebulae','?item wdt:P31 wd:Q42372; wdt:P59 ?value.', 'In which constellation is the nebula {name}?','A nebula is a cloud of gas or dust in space.')],
'World history':[
('Historic sites','?item wdt:P31 wd:Q23413; wdt:P17 ?value.', 'In which country is the castle {name}?','Castles are fortified buildings; the source gives this site’s location.'),
('Ancient sites','?item wdt:P31 wd:Q839954; wdt:P17 ?value.', 'In which country is the archaeological site {name}?','Archaeological sites preserve evidence of people and places from the past.'),
('Founders','?item wdt:P31 wd:Q3918; wdt:P112 ?value.', 'Who is recorded as a founder of {name}?','Universities can have multiple founders; this is one recorded founding credit.'),
('Historic events','?item wdt:P31 wd:Q178561; wdt:P276 ?value.', 'Where did {name} take place?','This card names a historical battle’s location without descriptions of violence.'),
('Inventions','?item wdt:P61 ?value; wdt:P31 wd:Q151885.', 'Who is credited with discovering {name}?','Discovery credits can be shared and historical accounts can differ.'),
('Museums','?item wdt:P31 wd:Q33506; wdt:P131 ?value.', 'Which administrative area is home to {name}?','Museums preserve objects and help people learn about the past.')]
}
SPECS['World history'] += [
('University foundations','?item wdt:P31 wd:Q3918; p:P571/psv:P571 ?dateNode. ?dateNode wikibase:timeValue ?value; wikibase:timePrecision ?precision. FILTER(?precision >= 9 && ?value < "2027-01-01T00:00:00Z"^^xsd:dateTime)', 'In which year was {name} founded?','A recorded foundation year; dates can refer to predecessor institutions. The source explains the history.'),
('Historical dates','?item wdt:P31 wd:Q178561; p:P585/psv:P585 ?dateNode. ?dateNode wikibase:timeValue ?value; wikibase:timePrecision ?precision. FILTER(?precision >= 9 && ?value < "2000-01-01T00:00:00Z"^^xsd:dateTime)', 'In which year did {name} take place?','A recorded year for this historical event. No descriptions of violence are included.')]
FAILED=set()
def fetch(category,number,spec):
 if (category,number) in FAILED:return {'rows':[]}
 path=ROOT/f'facts-source-{category.lower().replace(" ","-")}-{number}.json'
 if path.exists():return json.loads(path.read_text())
 if '--offline' in sys.argv:return {'rows':[]}
 sub,pattern,_,_=spec
 q='SELECT DISTINCT ?item ?itemLabel ?value ?valueLabel WHERE { { SELECT DISTINCT ?item ?value WHERE { '+pattern+' ?article schema:about ?item; schema:isPartOf <https://en.wikipedia.org/>. } LIMIT 650 } SERVICE wikibase:label { bd:serviceParam wikibase:language "en". } }'
 url='https://query.wikidata.org/sparql?'+urllib.parse.urlencode({'query':q,'format':'json'})
 for attempt in range(1):
  try:
   req=urllib.request.Request(url,headers={'User-Agent':'MicroEducation/1.0 (https://micro.mu; CC0 educational snapshot)','Accept':'application/sparql-results+json'})
   rows=json.load(urllib.request.urlopen(req,timeout=75))['results']['bindings']
   path.write_text(json.dumps({'query':q,'retrieved':'2026-12-03','rows':rows},ensure_ascii=False))
   print(category,sub,len(rows),flush=True);return json.loads(path.read_text())
  except Exception as e:
   print('Fetch failed',category,sub,str(e),flush=True)
   FAILED.add((category,number))
   return {'rows':[]}
def compile_all():
 import concurrent.futures,collections
 jobs=[(cat,i,s) for cat,ss in SPECS.items() for i,s in enumerate(ss)]
 with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool: list(pool.map(lambda a:fetch(*a),jobs))
 facts=[];stats={}
 for cat,ss in SPECS.items():
  pools=[];seen=set()
  for i,(sub,_,question,note) in enumerate(ss):
   data=fetch(cat,i,ss[i]);rows=data['rows'];bucket=[]
   names={}
   for r in rows:names.setdefault(r.get('itemLabel',{}).get('value',''),set()).add(r['item']['value'])
   for r in rows:
    name=r.get('itemLabel',{}).get('value','');value=r.get('valueLabel',r.get('value',{})).get('value','');qid=r['item']['value'].rsplit('/',1)[-1]
    if len(names.get(name,[]))>1:continue
    if re.fullmatch('Q[0-9]+',name) or re.fullmatch('Q[0-9]+',value) or not value or name.lower()==value.lower():continue
    if len(name)>85 or len(value)>100:continue
    if r.get('value',{}).get('datatype','').endswith('#dateTime'):
     match=re.match(r'(-?)([0-9]+)-',value)
     if not match:continue
     value=str(int(match.group(2)))+(' BCE' if match.group(1) else ' CE')
    if any(w in (name+' '+value).lower() for w in ['sexual','penis','vagina','porn','rape','suicide','massacre','genocide']):continue
    key=(qid,sub)
    if key in seen:continue
    seen.add(key)
    bucket.append([cat,{'Animals':'🐾','Earth':'🌍','Space':'✦','World history':'🏛'}[cat],question.format(name=name),value,note,'https://www.wikidata.org/wiki/'+qid,sub])
   random.Random(14).shuffle(bucket);pools.append(bucket)
  selected=[]
  while len(selected)<1000 and any(pools):
   for bucket in pools:
    if bucket and len(selected)<1000:selected.append(bucket.pop())
  facts+=selected;stats[cat]=len(selected)
 (ROOT/'fact-library.json').write_text(json.dumps(facts,ensure_ascii=False,indent=2)+'\n')
 print('TOTALS',stats,flush=True)
if __name__=='__main__':compile_all()
