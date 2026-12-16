"""BibTeX in and out."""
import re

import bibtexparser
from bibtexparser.bparser import BibTexParser
from bibtexparser.customization import convert_to_unicode

from .store import Paper

KNOWN = {'ID', 'ENTRYTYPE', 'title', 'author', 'year', 'journal', 'booktitle', 'publisher', 'doi', 'url', 'abstract',
         'eprint', 'archiveprefix', 'primaryclass'}


def split_authors(s: str) -> list[str]:
    """BibTeX authors: "Yao, Shunyu and Zhao, Jeffrey" or "Shunyu Yao and Jeffrey Zhao"."""
    out = []
    for a in re.split(r'\s+and\s+', s.strip()):
        a = ' '.join(a.split()).strip('{}')
        if not a:
            continue
        if ',' not in a and ' ' in a:
            given, family = a.rsplit(' ', 1)
            a = f'{family}, {given}'
        out.append(a)
    return out


def detex(s: str) -> str:
    return ' '.join(s.replace('{', '').replace('}', '').split())


def parse(text: str) -> list[Paper]:
    parser = BibTexParser(common_strings=True)
    parser.customization = convert_to_unicode
    parser.ignore_nonstandard_types = False
    db = bibtexparser.loads(text, parser=parser)
    papers = []
    for e in db.entries:
        year = re.search(r'\d{4}', e.get('year', ''))
        arxiv = e.get('eprint', '') if e.get('archiveprefix', '').lower() == 'arxiv' else ''
        papers.append(Paper(
            key=e.get('ID', ''),
            title=detex(e.get('title', '')),
            authors=split_authors(e.get('author', '')),
            year=int(year.group()) if year else None,
            venue=detex(e.get('journal') or e.get('booktitle') or e.get('publisher') or ''),
            doi=e.get('doi', '').removeprefix('https://doi.org/'),
            arxiv=arxiv,
            url=e.get('url', ''),
            abstract=detex(e.get('abstract', '')),
            kind=e.get('ENTRYTYPE', 'misc').lower(),
            source='bibtex',
            extra={k: v for k, v in e.items() if k not in KNOWN},
        ))
    return papers


def escape(s: str) -> str:
    return re.sub(r'([&%$#_])', r'\\\1', s)


def entry(p: Paper) -> str:
    venue_field = {'inproceedings': 'booktitle', 'incollection': 'booktitle', 'book': 'publisher'}.get(p.kind, 'journal')
    fields = [('title', '{' + escape(p.title) + '}'), ('author', ' and '.join(p.authors))]
    if p.year:
        fields.append(('year', str(p.year)))
    if p.venue and not (p.arxiv and p.venue == 'arXiv'):
        fields.append((venue_field, escape(p.venue)))
    if p.doi:
        fields.append(('doi', p.doi))
    if p.arxiv:
        fields += [('eprint', p.arxiv), ('archivePrefix', 'arXiv')]
    if p.url:
        fields.append(('url', p.url))
    fields += [(k, str(v)) for k, v in sorted(p.extra.items())]
    body = ',\n'.join(f'  {k} = {{{v}}}' for k, v in fields if v)
    return f'@{p.kind}{{{p.key},\n{body}\n}}\n'


def export(papers: list[Paper]) -> str:
    return '\n'.join(entry(p) for p in sorted(papers, key=lambda p: p.key))
