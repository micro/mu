"""Build Arabic Basics from the versioned content and audio manifest."""
import json
from expanded import ROOT,build_arabic
app=build_arabic()
(ROOT/'arabic-payload.json').write_text(json.dumps(app,ensure_ascii=False))
print('Built Arabic Basics:',len(app['html'].encode()),'bytes')
