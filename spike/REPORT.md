# Phase 0 spike — report (2026-12-16)

Five risky parts of the design, tested before any app code. Design: `~/.claude/plans/research-companion.md`.

**Result: the plan holds.** Each part works. Three gaps were found and none of them blocks the design: biber for biblatex templates, a SyncTeX parser, and MLflow's install size.

Machine: Linux, RTX 5090, Ollama. No Anthropic or AWS credentials, so every model test used local models.

## 1. Journal templates with Tectonic

`latex/`. Tectonic 0.17.0, the static Linux binary from GitHub (`bin/`, not committed). Each test paper has a citation, an equation, a figure, cross-references and a BibTeX bibliography.

| Template | First build (empty cache) | Offline rebuild | Citations |
|---|---|---|---|
| Default (`article` + natbib) | 233 s | 0.7 s | resolved |
| IEEEtran | 8 s | 0.5 s | resolved |
| acmart (sigconf) | 117 s | 6.3 s | resolved |
| elsarticle | 6 s | 0.5 s | resolved |
| llncs | 6 s | 0.5 s | resolved |
| JMLR, imported (`jmlr2e.sty` dropped into the folder) | 5 s | — | resolved |

- All five built classes come from Tectonic's bundle. An imported journal style file in the paper folder works as-is.
- The first build downloads the bundle's index and the packages it needs. Most of the 233 s was that one-time download. acmart's fonts took most of its 117 s. The cache was 54 MB after all six.
- `--only-cached` builds offline once a template has been built once.
- **Gap: biblatex.** Tectonic runs BibTeX itself but calls an external `biber` for biblatex, and there's none here. Templates that use biblatex need a biber binary that matches the bundle's biblatex version, shipped with the app. Most journal templates use BibTeX (all five above do).
- **To do in the app:** fetch Tectonic on first run (or ship it), and pre-warm the cache for the default template so the first paper builds quickly.

## 2. SyncTeX: jump between source and PDF

Tectonic writes `main.synctex.gz` with `--synctex`. Checked with the `synctex` CLI on the default paper:

- Source → PDF: line 6 → page 1 at (108, 252). Line 12 → page 2. The lookup needs the absolute source path, as Tectonic records it.
- PDF → source: three points on page 1 → lines 5, 17 and 10, the right lines.
- **Gap: a parser.** The `synctex` CLI comes with TeX Live, not Tectonic. The app needs its own parser for the `.synctex.gz` format, in Go or TypeScript. LaTeX Workshop has an MIT-licensed TypeScript one to learn from. Wiring it to pdf.js is phase 6 work.

## 3. One experiment run, captured end to end

`runs/runner.py`, `runs/train.py`. A demo project (git + DVC + MLflow with SQLite, in `runs/demo/`, not committed). The training script uses the normal `mlflow` API. The runner starts the run and passes `MLFLOW_RUN_ID`, so the script's `mlflow.start_run()` attaches to it.

Each run records: the git commit (a dirty `code/` is refused), DVC data hashes (data that doesn't match its `.dvc` files is refused), the command, a hash of the Python environment and its full package list, Python version, GPU, host and backend. Output, logs and `outputs/` go in as artifacts.

| Run | Commit | Data | Params | Final MAE |
|---|---|---|---|---|
| 1 | 1b11df0 | v1 9ccb1e77 | 50 trees, lr 0.1 | 48.3974 |
| 2 | 1b11df0 | v1 9ccb1e77 | 200 trees, lr 0.05 | 48.7512 |
| 3 | 4a063d3 | v2 124f9c70 (half the rows) | 50 trees, lr 0.1 | 56.1757 |
| 4 = run 1 again | 1b11df0 | v1 9ccb1e77 | 50 trees, lr 0.1 | **48.3974** |

Run 4 was made from run 1's record after the data had changed: a git worktree at the old commit, `dvc checkout` from the shared cache, the same command. It matched run 1 exactly.

- **Gap: size.** `mlflow-skinny` can't use a SQLite store, so the full `mlflow` package is needed: 758 MB of environment against 535 MB. It's one-time, cached by uv, and shared by every project. The MLflow server and UI it brings aren't used.
- **Found: artifact location.** MLflow put the artifacts in `mlruns/` under the runner's working folder, not in the project. The app must create each experiment with an explicit artifact location (`<project>/runs/artifacts`, or S3).
- Not tested: GPU runs (same path), the S3 remote for DVC (`dvc[s3]` installs fine) and cluster backends.

## 4. Shipping the Python service

`sidecar/pyproject.toml`: FastAPI, PyMuPDF, MarkItDown, trafilatura, Jupyter, the graph libraries, MLflow, DVC with S3, boto3, and the Anthropic and OpenAI SDKs. 223 packages, locked with `uv lock`.

- Cold install with an empty cache, including the download of Python 3.12 itself: **26 s** on this connection. 1.2 GB of cache, 108 MB of Python. The environment is 24 MB because uv hard-links from its cache.
- Imports of everything at once: 5.7 s. The service should import MLflow and DVC only when they're first used.
- **Plan:** ship the uv binary with the app. On first run, uv installs Python and the locked environment into the app's data folder. Same as the Zettelkasten, but without needing uv on the machine. GLiNER and PyTorch stay an optional extra, as in the Zettelkasten.

## 5. Cited Q&A over 20 papers

`qa/fetch.py`, `qa/qa.py`. 20 open-access papers found and fetched through the arXiv API (LLM agents and simulation). PDFs not committed. Reference lists cut, 250-word chunks with page numbers, `nomic-embed-text` embeddings: 735 chunks, embedded in 19 s.

One question per paper, written by a model from that paper's abstract, plus three questions the library can't answer. Answers by `qwen3-30b-a3b` (Q4, local). Every cited sentence checked against its cited excerpts by a different model (`gemma3-27b`). Results: `qa/results-qwen3-30b-a3b-16k.json`.

| Measure | Result |
|---|---|
| Right paper in the top 8 excerpts | 20 / 20 |
| Answered | 18 / 20 (2 said "not in library" though the right excerpts were there) |
| Answer cites the right paper | 18 / 20 |
| Claims supported by their cited excerpt | 79 / 90 |
| Partly supported | 6 |
| Unsupported | 0 |
| Sentences with no citation | 5 (mostly summing-up sentences) |
| Out-of-scope questions refused | 3 / 3 |
| Median answer time | 4.9 s |

**With Claude (2026-12-20).** The same 23 questions, answered by `claude-opus-5-5` through the Anthropic API, checked by the same local `gemma3-27b`. Results: `qa/results-claude-opus-5-5.json`.

| Measure | Qwen3 30B | Claude Opus 5.5 |
|---|---|---|
| Answered | 18 / 20 | 18 / 20 (2 "not in library" with the right excerpts retrieved, one the same as Qwen's) |
| Answer cites the right paper | 18 / 20 | 18 / 20 |
| Claims supported | 79 / 90 | 71 / 83 |
| Partly supported | 6 | 3 |
| Unsupported | 0 | 0 |
| Sentences with no citation | 5 | 9 (6 say what the excerpts don't cover, 3 are claims) |
| Out-of-scope refused | 3 / 3 | 3 / 3 |
| Median answer time | 4.9 s | 4.1 s |

Claude flags gaps more: two thirds of its uncited sentences say what the excerpts don't state.

- The local model is good enough to build on. Retrieval is strong at this size.
- The claim check should drop or re-cite uncited sentences, as the Zettelkasten's check does with unsupported claims.
- **Caveats.** Questions written from abstracts are easier than real ones. The judge is local and lenient. 20 papers is small: retrieval at 500+ papers needs testing, and probably a reranker (`Qwen3-Reranker` is installed).
- **Still to do:** the same run with Claude, directly and through Bedrock, once a key is set. A hand-written set of harder questions, including ones that need two papers.

## What changes in the plan

- Ship uv, Tectonic and a matching biber with the app, fetched on first run.
- Pre-warm the Tectonic cache for the default template.
- Write a SyncTeX parser (phase 6).
- The full MLflow package, imported lazily.
- Set MLflow's artifact location explicitly for every experiment.
- The claim check from the Zettelkasten moves into the shared Python package, with a rule for uncited sentences.
- Add a reranker test at 500 papers to phase 3.
