"""Build fixed synthetic pronunciation assets; never contacts TTS at app runtime."""
from pathlib import Path
import json,hashlib,urllib.request,urllib.parse,subprocess,concurrent.futures,time
ROOT=Path(__file__).parent
CACHE=ROOT/'audio-clips';CACHE.mkdir(exist_ok=True)
items=[];cat=''
for line in (ROOT/'arabic-vocabulary.txt').read_text().splitlines():
 if line.startswith('# '):cat=line[2:]
 elif line:
  ar,roman,en=line.split('|');items.append([cat,ar,roman,en,''])
(ROOT/'arabic-library.json').write_text(json.dumps(items,ensure_ascii=False,indent=2)+'\n')
def get(item):
 ar=item[1];key=hashlib.sha256(ar.encode()).hexdigest()[:20];out=CACHE/(key+'.mp3')
 if out.exists():return
 url='https://translate.google.com/translate_tts?'+urllib.parse.urlencode({'ie':'UTF-8','q':ar,'tl':'ar','client':'tw-ob'})
 for attempt in range(3):
  try:
   data=urllib.request.urlopen(url,timeout=30).read()
   if not data:raise ValueError('empty audio')
   p=subprocess.run(['ffmpeg','-v','error','-i','pipe:0','-ar','22050','-ac','1','-b:a','32k','-f','mp3','pipe:1'],input=data,capture_output=True,check=True)
   out.write_bytes(p.stdout);return
  except Exception as e:
   if attempt==2:raise
   time.sleep(2+attempt*2)
with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
 for i,_ in enumerate(pool.map(get,items)):
  if (i+1)%25==0:print('Audio',i+1,'/',len(items),flush=True)
# PCM concatenation gives exact segment boundaries; one independently loadable file per category.
manifest={};outdir=ROOT/'arabic-audio';outdir.mkdir(exist_ok=True)
for ci,cat in enumerate(dict.fromkeys(i[0] for i in items)):
 pcm=bytearray();records=[]
 for it in (i for i in items if i[0]==cat):
  key=hashlib.sha256(it[1].encode()).hexdigest()[:20]
  samples=subprocess.run(['ffmpeg','-v','error','-i',str(CACHE/(key+'.mp3')),'-f','s16le','-ar','22050','-ac','1','pipe:1'],capture_output=True,check=True).stdout
  start=len(pcm)/44100;pcm.extend(samples);end=len(pcm)/44100;pcm.extend(bytes(22050)) # half second gap
  records.append((it[1],start,end))
 name=f'category-{ci+1}.mp3'
 subprocess.run(['ffmpeg','-v','error','-y','-f','s16le','-ar','22050','-ac','1','-i','pipe:0','-b:a','32k',str(outdir/name)],input=pcm,check=True)
 for ar,start,end in records:manifest[ar]=[name,round(start,4),round(end,4)]
 print(name,(outdir/name).stat().st_size,flush=True)
(ROOT/'arabic-audio-manifest.json').write_text(json.dumps(manifest,ensure_ascii=False,indent=2)+'\n')
