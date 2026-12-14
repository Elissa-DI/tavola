# Building the Tavola AI assistant — a build guide (for you to code)

> **Who this is for:** you, building the AI service yourself while studying AI.
> It assumes you're comfortable with Python, pandas and scikit-learn (your house-
> price / churn work) and newer to LLMs, RAG and model serving. It won't write the
> service for you — it gives you the architecture, the honest model strategy, the
> stack (all free/open), code skeletons, and a phased plan so you can struggle
> through the right things in the right order.

---

## 0. The one big decision: a separate FastAPI service

**Yes — deliver a Python FastAPI microservice**, not AI code inside the Go
backend. Here's the reasoning so you can defend it:

- The ML/LLM ecosystem (PyTorch, Transformers, sentence-transformers, scikit-
  learn) is Python. Rewriting it in Go would be fighting the tools.
- Keeping it separate means the Go API stays a clean, fast gateway and the AI
  service can be scaled, restarted, or GPU-scheduled independently.
- It matches what you already know: a FastAPI app that loads models and exposes
  endpoints is the same shape as serving your churn model.

So the deliverable is: **`tavola-ai/`, a containerized FastAPI service** that the
Go backend calls over HTTP on the internal network. The Go side already has an
`ai_assistant` module flag and an `AIConfig`; you'll add an `AI_SERVICE_URL` and
call this service when the module is on.

```
┌────────────┐   HTTP (internal)   ┌──────────────────────────┐
│  Go API    │ ──────────────────▶ │  tavola-ai (FastAPI)      │
│ (Tavola)   │   /chat /suggest    │                          │
└────────────┘                     │  ├─ LLM layer (local)     │
      │                            │  ├─ RAG (pgvector)        │
      │ shares                     │  └─ your trained models   │
      ▼                            └──────────┬───────────────┘
┌────────────┐                                │ reads menu/orders/guests
│ PostgreSQL │◀───────────────────────────────┘ (+ a vector column)
└────────────┘
```

---

## 1. The honest model strategy (read this twice)

You said two things: *"I want to train mine"* and *"for speaking like an LLM I
can use a free base model."* That instinct is exactly right — split the problem
into two layers, because they have very different feasibility:

**Training a large language model from scratch is not realistic for one person.**
It costs millions of dollars and thousands of GPUs. Do **not** try to. What *is*
realistic, in increasing difficulty:

| Layer | What it does | Your move | Feasible? |
|-------|--------------|-----------|-----------|
| **A. Conversation ("speaking")** | understand/answer in natural language | run a **free open-weights model locally** | ✅ now |
| **B. Grounding (RAG)** | answer from *this venue's* menu/data, not made-up facts | retrieval + prompt, no training | ✅ now |
| **C. Predictive models** | forecast demand, recommend items, score churn | **train your own** (your strength!) | ✅ now |
| **D. Fine-tuning the LLM** | make the open model sound/behave on-brand | **LoRA/QLoRA** on a small base later | ⚠️ later |
| **E. Pre-training an LLM** | your own foundation model | — | ❌ don't |

So: **use a free open model for layer A**, build **RAG for layer B**, and **train
your own models for layer C** (this is where "train mine" genuinely pays off and
where your experience fits). Layer D is a stretch goal once A–C work.

---

## 2. Layer A — the free "thinking" model

You never pay and never call a hosted API. You run **open-weights** models on
your own machine. The easiest on-ramp is **[Ollama](https://ollama.com)** — one
install, then `ollama pull <model>` and it serves an HTTP API locally.

Pick a **small instruct model** (you'll struggle with hardware otherwise):

| Model | Size | Notes |
|-------|------|-------|
| `llama3.2:3b` | 3B | great general small model |
| `qwen2.5:3b` / `qwen2.5:7b` | 3B/7B | strong at following instructions + JSON |
| `phi3:mini` | 3.8B | tiny, punchy, CPU-friendly |
| `gemma2:2b` | 2B | smallest, for weak hardware |

**Hardware reality** (you said you'll struggle — plan for it):
- These are **quantized** (e.g. Q4) so a 3B model needs ~2–4 GB RAM/VRAM.
- No GPU? They run on CPU — slower (a few tokens/sec) but they *work*. Start
  with `gemma2:2b` or `phi3:mini` on CPU.
- A consumer GPU with 6–8 GB VRAM runs 3B–7B comfortably.
- Keep context short and answers short; that's the biggest speed lever.

Minimal call (Ollama exposes `/api/chat` on `localhost:11434`):

```python
import httpx

async def llm_chat(system: str, user: str) -> str:
    async with httpx.AsyncClient(timeout=120) as c:
        r = await c.post("http://localhost:11434/api/chat", json={
            "model": "qwen2.5:3b",
            "messages": [
                {"role": "system", "content": system},
                {"role": "user", "content": user},
            ],
            "stream": False,
            "options": {"temperature": 0.2},  # low = factual, less rambling
        })
    r.raise_for_status()
    return r.json()["message"]["content"]
```

> Why not run raw `transformers`? You can, and should learn it — but Ollama/
> llama.cpp handle quantization, batching and a clean API for you. Learn
> `transformers` when you get to fine-tuning (layer D).

---

## 3. Layer B — RAG, so it answers about *your* data

An LLM alone will **hallucinate** your menu. The fix is **Retrieval-Augmented
Generation**: fetch the real facts first, then ask the model to answer *using
only those facts*. This is the single most important technique in the whole
service and it needs **no training**.

The flow:

```
question ─▶ embed question ─▶ vector search over your content
                                      │ top-k chunks (menu items, policies…)
                                      ▼
            build a prompt: "Using ONLY the context below, answer…"
                                      ▼
                               LLM (layer A) ─▶ grounded answer
```

**Embeddings (free, tiny):** `sentence-transformers`, model
`all-MiniLM-L6-v2` (384-dim, runs on CPU in milliseconds).

**Vector store — reuse your Postgres.** Install the **`pgvector`** extension
(you already have Postgres; no new database). Add a table:

```sql
CREATE EXTENSION IF NOT EXISTS vector;
CREATE TABLE ai_chunks (
    id         BIGSERIAL PRIMARY KEY,
    venue_id   UUID NOT NULL,
    source     TEXT NOT NULL,        -- 'menu_item' | 'policy' | 'faq' ...
    ref_id     UUID,
    content    TEXT NOT NULL,
    embedding  vector(384)
);
CREATE INDEX ON ai_chunks USING ivfflat (embedding vector_cosine_ops);
```

**Indexing job:** for each venue, turn menu items (name + description + price +
tags), policies and FAQs into short text chunks, embed them, store them. Re-run
when the menu changes (or nightly). Keep it **venue-scoped** — never retrieve one
venue's data for another.

```python
from sentence_transformers import SentenceTransformer
emb = SentenceTransformer("all-MiniLM-L6-v2")

def embed(texts: list[str]) -> list[list[float]]:
    return emb.encode(texts, normalize_embeddings=True).tolist()

# retrieval (cosine distance; <=> is pgvector's operator)
RETRIEVE = """
SELECT content FROM ai_chunks
WHERE venue_id = $1
ORDER BY embedding <=> $2
LIMIT 5
"""
```

**The grounded prompt (this is where you stop hallucinations):**

```
SYSTEM:
You are the assistant for {venue_name}. Answer ONLY using the Context.
If the answer isn't in the Context, say you don't have that information.
Never invent menu items, prices, or policies.

Context:
{retrieved_chunks}

USER: {question}
```

Low temperature + "only use the context" + "say you don't know" is 80% of making
a small model trustworthy.

---

## 4. Layer C — the models you actually train (your zone)

This is where your churn/regression experience maps directly, and where "train
mine" is true and valuable. You already have the data: Phases 5–7 produce
**orders, invoices, payments, guests** — a real dataset. Start simple
(scikit-learn, the tools you know), not deep learning.

Ideas, easiest first:

1. **Item recommender** ("guests who ordered X also ordered Y").
   - Start with co-occurrence counts / association rules from `order_items`.
   - Upgrade to matrix factorization or item-kNN later.
2. **Guest churn score** — *you've literally done this.* Features from the
   `guests` table (recency, frequency, spend, tenure) → probability a guest
   lapses. Feed it back to the loyalty win-back journey.
3. **Demand forecasting** — per-item or per-day sales from order history. Start
   with a moving average / `statsmodels` or `Prophet`; upgrade to gradient
   boosting with calendar features.
4. **Tip/▮basket prediction, table-turn-time estimation** — regression, like
   your house-price model.

Serve each as a function/endpoint in the same FastAPI app. Train offline in a
notebook, save with `joblib`, load at startup — exactly your existing workflow.

```python
import joblib
churn_model = joblib.load("models/churn_v1.joblib")

def churn_score(features: dict) -> float:
    X = build_feature_row(features)        # pandas, like your projects
    return float(churn_model.predict_proba(X)[0, 1])
```

> Train/track these with a notebook + a `models/` folder first. Add MLflow for
> experiment tracking only once you have 2–3 models and it starts to hurt.

---

## 5. The FastAPI service — structure & contracts

Suggested repo layout:

```
tavola-ai/
├─ app/
│  ├─ main.py           # FastAPI app, routes
│  ├─ deps.py           # settings, db pool, model loading
│  ├─ llm.py            # Ollama client (layer A)
│  ├─ rag.py            # embed + retrieve + prompt (layer B)
│  ├─ ml/               # your trained models (layer C)
│  │  ├─ churn.py
│  │  └─ recommend.py
│  ├─ indexer.py        # builds ai_chunks
│  └─ schemas.py        # pydantic request/response models
├─ models/              # saved .joblib / weights (gitignored if large)
├─ notebooks/           # training & evaluation
├─ tests/
├─ requirements.txt
├─ Dockerfile
└─ README.md
```

Core endpoints (keep the contract small and typed with pydantic):

| Method | Path | Purpose |
|--------|------|---------|
| `GET`  | `/health` | liveness (the Go side checks this) |
| `POST` | `/chat` | grounded Q&A for a venue (RAG + LLM) |
| `POST` | `/suggest` | upsell/menu suggestions (recommender) |
| `POST` | `/guests/{id}/churn` | churn score for a guest |
| `POST` | `/index/{venue_id}` | (re)build that venue's chunks |

```python
# schemas.py
from pydantic import BaseModel

class ChatRequest(BaseModel):
    venue_id: str
    question: str
    history: list[dict] = []     # optional prior turns

class ChatResponse(BaseModel):
    answer: str
    sources: list[str] = []      # the chunks used — show your work

# main.py
@app.post("/chat", response_model=ChatResponse)
async def chat(req: ChatRequest):
    chunks = await retrieve(req.venue_id, req.question)   # layer B
    prompt = build_prompt(req.venue_id, chunks, req.question)
    answer = await llm_chat(prompt.system, prompt.user)   # layer A
    return ChatResponse(answer=answer, sources=chunks)
```

---

## 6. Wiring it to the Go backend

- Add `AI_SERVICE_URL` (e.g. `http://tavola-ai:8000`) to the Go config beside the
  existing `AIConfig`. Keep `AI_ENABLED` as the master switch.
- Gate the feature with the existing **`ai_assistant` module** per venue, so only
  venues that turned it on reach the service.
- The Go handler calls the FastAPI endpoints with a short timeout and **fails
  soft** — if the AI service is down, the rest of Tavola keeps working (same
  fail-open philosophy as Redis).
- **Service-to-service auth:** a shared secret header (e.g. `X-AI-Key`) the Go
  side sends and FastAPI checks. Don't expose the AI service publicly.
- **Privacy:** everything runs on your own infra, so no guest PII leaves your
  network — keep it that way. Don't add any third-party API later without
  revisiting this. (Ties to the erasure spec in `PERFECTIONISM_LEVEL_1.md`: AI
  chunks derived from a guest must be deletable too.)

---

## 7. Build it in this order (don't skip ahead)

1. **Skeleton + health.** FastAPI app, `/health`, Dockerfile, Go calls it and
   logs the result. Prove the plumbing before any model.
2. **LLM echo.** `/chat` that just forwards to Ollama with a fixed system prompt.
   No RAG yet. Feel the latency; pick your model size.
3. **RAG.** pgvector table, the indexer, retrieval, grounded prompt. Now it
   answers real menu questions. This is the first genuinely useful milestone.
4. **One trained model.** Port your churn approach onto the `guests` data; expose
   `/guests/{id}/churn`; feed it into the loyalty win-back. Reuses your strength.
5. **Recommender** → `/suggest`, surfaced at ordering time.
6. **Evaluation & hardening** (next section).
7. **(Stretch) Fine-tune** a small base with LoRA/QLoRA so it sounds on-brand.

Ship 1–3 before touching 4+. Each step is independently useful.

---

## 8. Evaluation & safety (don't skip — this is the AI you're studying)

- **Grounding test set.** Write ~30 real questions with known answers; measure
  how often the model answers from context vs hallucinates. Track this number as
  you change prompts/models — it's your core metric.
- **"I don't know" is a correct answer.** Reward the model for refusing when the
  context lacks the fact. A confident wrong price is far worse than "I'm not
  sure."
- **Guardrails.** Cap output length, strip prompt-injection attempts in retrieved
  content, never let the model perform actions (it only answers; the Go backend
  does the doing).
- **Classic-ML metrics you know** — AUC/precision-recall for churn, MAE/RMSE for
  forecasting. Keep a held-out set; version each model (`churn_v1`, `v2`).
- **Latency budget.** Small model + short context + low `max_tokens`. If `/chat`
  is too slow on CPU, drop to `gemma2:2b` or add a GPU.

---

## 9. Learning path (you're studying — lean into it)

- **RAG & embeddings:** sentence-transformers docs; the pgvector README. Build
  the retrieval by hand once before reaching for LangChain/LlamaIndex — you'll
  understand what they hide.
- **Serving open models:** Ollama docs, then llama.cpp, then `transformers`
  `pipeline` so you know the layers under Ollama.
- **Fine-tuning (layer D):** read about **LoRA/QLoRA** and the `peft` + `trl`
  libraries. You can QLoRA a 3B model on a single consumer GPU or a free Colab/
  Kaggle GPU session — that's your realistic path to "a model I trained," without
  paying anyone.
- **Keep your ML muscles:** the predictive models (layer C) are where your 3
  projects transfer directly — do those early for quick wins and motivation.

---

## 10. What you'll deliver (summary)

- A **`tavola-ai/` FastAPI service** (Python), containerized, on the internal
  network — **not** a hosted-API client, **not** a model trained from scratch.
- A **local open-weights LLM** (via Ollama) for conversation — free, no API bills.
- A **RAG layer on pgvector** (reusing your Postgres) that grounds every answer
  in the venue's real data.
- **Your own trained models** (churn, recommender, forecasting) served from the
  same app — the part you build end-to-end with the skills you already have.
- A thin, **fail-soft integration** from the Go backend, gated by the
  `ai_assistant` module, with service-to-service auth and no PII leaving your
  infra.
- A **fine-tuned small model (LoRA)** as a later stretch goal, once A–C are solid.

Start at step 1 in section 7. When the Go-side integration contract is ready
(`AI_SERVICE_URL`, the module gate, the `X-AI-Key` header), that part can be
wired into this repo so your service drops straight in.
