"""Find and fetch open-access papers from arXiv: the AI-research path in miniature."""
import json, sys, time, urllib.parse, urllib.request
import xml.etree.ElementTree as ET
from pathlib import Path

UA = {'User-Agent': 'research-companion-spike/0.0 (desktop research app prototype)'}
NS = {'a': 'http://www.w3.org/2005/Atom'}
q = 'all:"large language model" AND (all:agent AND all:simulation)'
url = 'http://export.arxiv.org/api/query?' + urllib.parse.urlencode(
    {'search_query': q, 'start': 0, 'max_results': 20, 'sortBy': 'relevance'})
feed = ET.fromstring(urllib.request.urlopen(urllib.request.Request(url, headers=UA), timeout=60).read())
meta = []
for e in feed.findall('a:entry', NS):
    aid = e.find('a:id', NS).text.rsplit('/', 1)[-1]
    m = {'id': aid, 'title': ' '.join(e.find('a:title', NS).text.split()),
         'authors': [a.find('a:name', NS).text for a in e.findall('a:author', NS)],
         'year': e.find('a:published', NS).text[:4],
         'abstract': ' '.join(e.find('a:summary', NS).text.split())}
    out = Path('papers') / f'{aid}.pdf'
    if not out.exists():
        time.sleep(3)  # arXiv asks for one request every 3 seconds
        out.write_bytes(urllib.request.urlopen(urllib.request.Request(
            f'https://arxiv.org/pdf/{aid}', headers=UA), timeout=120).read())
    meta.append(m)
    print(aid, m['year'], m['title'][:80], file=sys.stderr)
Path('papers/meta.json').write_text(json.dumps(meta, indent=1))
