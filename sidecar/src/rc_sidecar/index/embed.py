"""Embeddings from an OpenAI-compatible endpoint. Ollama on this machine by default.

Some models want a task prefix on each text. Known ones are listed. Vectors come back unit
length, so a dot product is the cosine.
"""
from __future__ import annotations

import os
from dataclasses import dataclass

import httpx
import numpy as np

PREFIXES = {  # model name start → (document prefix, query prefix)
    'nomic-embed': ('search_document: ', 'search_query: '),
    'mxbai-embed': ('', 'Represent this sentence for searching relevant passages: '),
}
BATCH = 32


class EmbedError(Exception):
    pass


@dataclass
class Embedder:
    base_url: str = os.environ.get('RC_EMBED_URL', 'http://localhost:11434/v1')
    model: str = os.environ.get('RC_EMBED_MODEL', 'nomic-embed-text')
    api_key: str = os.environ.get('RC_EMBED_KEY', '')
    transport: httpx.BaseTransport | None = None

    @property
    def name(self) -> str:
        return f'{self.model}@{self.base_url}'

    def _prefix(self, query: bool) -> str:
        for start, (doc, q) in PREFIXES.items():
            if self.model.startswith(start):
                return q if query else doc
        return ''

    def _call(self, texts: list[str]) -> np.ndarray:
        headers = {'Authorization': f'Bearer {self.api_key}'} if self.api_key else {}
        try:
            with httpx.Client(transport=self.transport, timeout=120, headers=headers) as h:
                r = h.post(self.base_url.rstrip('/') + '/embeddings', json={'model': self.model, 'input': texts})
        except httpx.HTTPError as e:
            raise EmbedError(f'no answer from {self.base_url} ({type(e).__name__})') from e
        if r.status_code != 200:
            raise EmbedError(f'{self.base_url} answered {r.status_code}: {r.text[:200]}')
        data = sorted(r.json()['data'], key=lambda d: d['index'])
        v = np.array([d['embedding'] for d in data], dtype=np.float32)
        return v / np.maximum(np.linalg.norm(v, axis=1, keepdims=True), 1e-12)

    def documents(self, texts: list[str]) -> np.ndarray:
        p = self._prefix(False)
        return np.vstack([self._call([p + t for t in texts[i:i + BATCH]]) for i in range(0, len(texts), BATCH)])

    def query(self, text: str) -> np.ndarray:
        return self._call([self._prefix(True) + text])[0]

    def ping(self) -> str:
        """'' when the model answers, else why not."""
        try:
            self._call(['ping'])
            return ''
        except EmbedError as e:
            return str(e)
