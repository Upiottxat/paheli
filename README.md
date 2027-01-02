# paheli — Self-Improving Daily News Crossword Engine (Go)

Built for the **AI Engineer (Intern - Content Engine)** assignment at **dubdub**.

`paheli` turns a single day's real news into a guaranteed-valid **9×9, 8-word connected crossword**, plays it with a **strictly blind, stateless 3-persona player agent**, and **automatically improves itself across 5 rounds** using only play telemetry — zero manual edits between rounds.

## Architecture

- **Pure Go 1.26 (standard library only — zero external dependencies).**
- **LLM-agnostic OpenAI-compatible client (`internal/llm`)**: works with Groq, OpenAI, Gemini OpenAI endpoint, OpenRouter, Together, or local Ollama via `.env`. Includes HTTP `429`/`5xx` backoff, `response_format` / `json_validate_failed` fallback, markdown fence stripping, `reasoning_effort: "low"` for `gpt-oss` models, and per-role token usage tracking.
- **Date-verified News Ingester (`internal/news`)**: uses **Guardian Open Platform API** (clean full `bodyText`, exact dates, direct URLs) when `GUARDIAN_API_KEY` is set, or zero-key **Google News RSS** otherwise. Cached locally under `data/news/YYYY-MM-DD.json` for reproducible runs.
- **Hybrid Creator (`internal/creator` + `internal/grid`)**: LLM extracts 28–36 candidate `(answer, clue, topic, article_id)` entries; a deterministic **Go backtracking CSP solver** places exactly 8 connected words on a 9×9 grid with zero unintended extra runs and standard crossword numbering (`1D`, `3A`, …).
- **Strict Blindness Player (`internal/player`)**: compile-time `PlayerClue` struct omits `answer`, `topic`, and `source` URL. `news.DayBundle.ForPersona()` physically strips article bodies outside each persona's topic. Plays turn-by-turn (`temperature: 0.0`, no memory across puzzles), revealing crossing letters after correct solves and stopping strictly at miss limits (`sports_fan: 3`, `entertainment_fan: 4`, `current_affairs_fan: 6`).
- **Self-Improvement Loop (`internal/policy` + `internal/reflector`)**: starts from a deliberately naive `v0` baseline (`2/2/2/2` topics, `0.50` headline share, `medium`). After each round, deterministic telemetry computes `loss` (distance from `[5, 6]` across all 3 personas), `gave_up` count, in-topic vs out-of-topic solve rates, and headline vs body-only solve rates. An LLM Reflector proposes bounded policy patches (`±1` topic delta summing to 8, `±0.20` headline share, capped rules) persisted as `policy_v0.json` … `policy_v5.json` and logged to `improvement_log.json` / `improvement_log.md`.
- **Dual Validation**: in-process Go port of `check_puzzle.py` (`internal/schema/validate.go`) + official `python3 check_puzzle.py`.

## Setup

```bash
cp .env.example .env
# Fill LLM_BASE_URL, LLM_API_KEY, LLM_MODEL (and optional GUARDIAN_API_KEY)
go build -o paheli ./cmd/paheli
```

## Commands

```bash
# 1. Fetch & cache 8 distinct days of real news (5 train + 3 final)
./paheli fetch --dates 2026-12-25,2026-12-26,2026-12-27,2026-12-28,2026-12-29,2026-12-30,2026-12-31,2027-01-01

# 2. ONE command runs all 5 self-improvement rounds (no manual edits)
./paheli train --dates 2026-12-25,2026-12-26,2026-12-27,2026-12-28,2026-12-29 --out runs/train

# 3. Run frozen v5 policy on 3 unseen days -> final-1.json, final-2.json, final-3.json
./paheli final --policy runs/train/policies/policy_v5.json --dates 2026-12-30,2026-12-31,2027-01-01 --out runs/final

# 4. (Optional) Compare naive v0 vs learned v5 on the same 3 unseen days
./paheli ablation --v0 runs/train/policies/policy_v0.json --v5 runs/train/policies/policy_v5.json --dates 2026-12-30,2026-12-31,2027-01-01 --out runs/final/ablation.json

# 5. Verify with dubdub's official validator
python3 check_puzzle.py runs/final/final-1.json runs/final/final-2.json runs/final/final-3.json
```

## Tests & CI

Every PR and commit runs `gofmt`, `go vet ./...`, cross-package coverage (`-coverpkg=./...`, `78.0%` floor, `80.0%` PR diff coverage), and a strict test-pairing ratchet (`.ci/unpaired_go_baseline.txt` is empty).

```bash
go test -coverprofile=coverage.out -coverpkg=./... ./...
./scripts/ci/check_coverage.sh 78.0
./scripts/ci/check_test_pairing.sh
```

## Repository Contents

- `cmd/paheli/` — CLI entrypoint (`fetch | train | final | ablation | validate`)
- `internal/` — `config`, `schema`, `llm`, `news`, `grid`, `creator`, `player`, `policy`, `reflector`, `runner`
- `data/news/` — cached real daily news bundles (`2026-12-25.json` … `2027-01-01.json`)
- `runs/train/` — 5 training puzzles, versioned policies (`policy_v0.json` … `policy_v5.json`), `improvement_log.json`, `improvement_log.md`
- `runs/final/` — `final-1.json`, `final-2.json`, `final-3.json`
- `REPORT.md` — one-page summary of choices, rejections, learning results, and player limitations
