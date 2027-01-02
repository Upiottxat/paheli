# paheli — One-Page Summary Report

## 1. Key Choices
- **Go 1.26, pure standard library (zero external dependencies):** Instant builds, deterministic CI, easy for reviewers to inspect and run live.
- **Hybrid Creator (`LLM` + deterministic Go CSP grid builder):** The LLM selects 28–36 news-backed `(answer, clue, topic, article_id)` candidates; a Go backtracking solver enforces exact 9×9 geometry, 8 words, 4-connectivity, perpendicular-only crossings, zero unintended parallel runs, and standard numbering (`1D`, `3A`, …). This guarantees `check_puzzle.py`-valid puzzles 100% of the time.
- **Provider-agnostic OpenAI-compatible client (`.env`):** Uses `openai/gpt-oss-120b` for **Creator & Reflector** and `openai/gpt-oss-20b` for the **frozen Player** via Groq (separate free-tier quota buckets), with `reasoning_effort: "low"`, `json_validate_failed` fallback, empty-response retry, and linear HTTP 429 backoff.
- **Real dated news (`internal/news`):** Fetches and caches **Guardian Open Platform API** bundles (`data/news/2026-12-25.json` … `2027-01-01.json`, 22–24 articles/day) with exact `published_date == news_date`, clean URLs, and full `bodyText`.
- **Compile-time blind, 2-pass Player (`internal/player`):** `PlayerClue` omits `answer`, `topic`, and `source` URL; `ForPersona()` physically strips non-favourite article bodies to headlines only. Pass 1 commits confident guesses (revealing crossing letters on the harness board); Pass 2 retries remaining clues with revealed patterns. This cut API calls ~4× (~46 calls across all 5 train + 3 final puzzles) while staying strictly blind and stateless.
- **Bounded, versioned policy learning (`internal/policy` + `internal/reflector`):** Starts from a naive `v0` baseline (`2/2/2/2` topics, `0.50` headline share, `medium`). After each round, deterministic telemetry computes `loss` (distance from `[5, 6]`), `gave_up_count`, in-topic vs out-of-topic solve rates, and headline vs body-only solve rates. Bounded patches (`±1` topic delta summing to 8, `±0.20` headline share, max 8 rules) prevent wild oscillation.

## 2. What We Rejected
- **Asking the LLM to output the 9×9 grid directly:** Frequently violates connectivity, numbering, or introduces unintended 2-letter runs. Replaced with a deterministic Go CSP solver.
- **Mutating Go source code or unbounded prompt rewrites between rounds:** Risky, hard to audit, and can break compilation. Replaced with immutable JSON snapshots (`policy_v0.json` … `policy_v5.json`) with structured diffs in `improvement_log.json`.
- **Turn-by-turn single-clue player calls on free-tier Groq:** Used ~22 calls/round (~176 calls for 5+3), hitting Groq's 100 RPD cap midway through Round 3. Replaced with the cleaner, faster 2-pass player that also mirrors how humans skip hard clues and return after filling crossings.
- **Using `other` topic slots:** No persona reads full articles on `other`; the creator quickly learned to drop `other` from `2 → 0`.

## 3. What the Creator Learned (`v0 → v5`)
| Knob | `v0` (Round 1 start) | `v5` (after Round 5) |
|---|---|---|
| `topic_targets` | `sports:2, ent:2, ca:2, other:2` | `sports:3, ent:2, ca:3, other:0` |
| `target_headline_share` | `0.50` | `0.50` (oscillated `0.50 → 0.60 → 0.70 → 0.60 → 0.50`) |
| `clue_difficulty` | `medium` | `easy` (adjusted `medium → easy → medium → easy`) |
| `clue_rules` | 1 generic rule | 5 targeted rules (recognizable names/titles, concrete CA details) |
| `candidate_rules` | 1 generic rule | 4 rules (proper nouns/phrases for CA, athletes/teams for sports, franchises for ent) |

Across training (`runs/train/improvement_log.md`), the creator eliminated unaligned `other` slots on Round 1, noticed **zero in-topic solves** for `current_affairs` on hard days (Rounds 3 & 5), and added concrete anchoring rules (recognizable athlete/team names, famous titles, simpler current-affairs phrasing).

## 4. Did It Improve? (Honest Assessment)
- **Training rounds (1 → 5):** `Round 1: 5/5/4 (loss=1)` → `Round 2: 5/5/5 (loss=0)` → `Round 3: 2/3/3 (loss=7)` → `Round 4: 6/5/6 (loss=0)` → `Round 5: 3/5/3 (loss=4)`.
  - Two rounds hit **`loss = 0`** (all three personas inside `[5, 6]`), but single-day news variance caused oscillation rather than monotonic convergence.
- **Unseen final run (`v5`, all 3 `PASS` `check_puzzle.py`):**
  - `final-1 (2026-12-30)`: `sports=4/8, entertainment=2/8, current_affairs=5/8`
  - `final-2 (2026-12-31)`: `sports=7/8, entertainment=4/8, current_affairs=5/8`
  - `final-3 (2027-01-01)`: `sports=0/8, entertainment=2/8, current_affairs=4/8`
- **Honest verdict:** Learning produced **real, sensible structural improvements** (eliminating `other`, balancing `3/2/3`, writing sharper clue rules), **but did not reliably generalize across unseen days yet**. Two reasons stand out:
  1. Updating policy after *every single day* overfits to that day's news noise (e.g., `v5` lowered `target_headline_share` to `0.50` right after Round 5, making `final-3` much harder for headline-dependent personas).
  2. Our candidate sanitizer accepts valid clues without checking whether **the puzzle's actual news excerpt** (truncated to 160 chars in the player view) actually contains enough signal to deduce the answer — causing occasional blind misses (`sports=0` on `final-3` after hitting its 3-miss streak immediately!).

## 5. Where Our Player Is Unlike a Real Person
- **No background world knowledge or memory:** Strictly restricted to the truncated day's news view; a real fan recognizes famous films, teams, and politicians even without reading the excerpt.
- **Two-pass commitment, no backtracking:** Real solvers jump freely around the grid, pencil in tentative answers, and erase mistakes when crossings clash. Our player commits guesses sequentially and cannot undo a wrong fill.
- **Literal exact-string matching:** Plurals, alternate spellings, or abbreviations count as full misses.
- **Fixed persona strictness & miss streak:** Always quits at exactly `3 / 4 / 6` consecutive misses regardless of how close it is to finishing or how fun the clues are.
- **Same LLM family prior:** Using `gpt-oss-20b` as the player creates shared linguistic biases with `gpt-oss-120b` (the creator), unlike a human reader with independent intuition.
