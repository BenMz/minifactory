# minifactory

A software factory small enough to read in one sitting. Go, standard library only.

```
spec.md ──► agent loop ──► gates ──► pass? ──► sealed evals ──► score
               ▲             │ fail
               └─ feedback ◄─┘
```

## Start here (5 minutes, no API key)

```bash
go test ./...
go run ./cmd/factory -task wordcount -fake
go run ./cmd/evals -fake -label demo
```

Expected last lines:

```
gate pass   3/3  (what the factory believes)
hidden pass 2/3  (what is actually true)
```

`slugify` passes its gates but fails the sealed eval. That gap is the whole reason evals exist.

## Map of the code

| Loop | File | What it does |
|---|---|---|
| 1. Agent loop | `internal/agent/loop.go` | model → tool → observe → repeat, until `end_turn` or `MaxTurns` |
| Harness | `internal/agent/workspace.go` | sandbox, path confinement, tests are read-only |
| 2. Verification loop | `internal/factory/factory.go` | run gates, turn failures into feedback, retry up to `MaxAttempts` |
| Gates | `internal/gates/gates.go` | build → vet → test, cheap first, stop at first failure |
| 4. Improvement loop | `internal/evals/evals.go` | run every task in parallel, score with sealed tests, append to `results.jsonl` |
| Model | `internal/llm/` | OpenRouter adapter over plain HTTP, plus a scripted `Fake` |

Loop 3 (event-driven: an issue or a cron triggers the factory) is Phase 5.

## A task

```
tasks/<name>/
  starter/   copied into the sandbox: go.mod, spec.md, visible_test.go  (gates use these)
  sealed/    hidden_test.go.txt, copied in only after the agent is done  (evals use this)
  fake/      attempt1.go.txt, attempt2.go.txt …  scripted answers for -fake
```

## Real model (OpenRouter)

Get a key at openrouter.ai, then:

```bash
export OPENROUTER_API_KEY=sk-or-...
export OPENROUTER_MODEL=anthropic/claude-sonnet-5   # optional, this is the default
go run ./cmd/factory -task slugify
go run ./cmd/evals -label baseline
```

Any model slug from openrouter.ai/models works, as long as the model supports tool calling.
Comparing models is one env var: run evals with `-label sonnet`, change `OPENROUTER_MODEL`, run with `-label other`.

`internal/llm/openrouter.go` is an adapter: it translates the internal block format to
OpenAI-style `tool_calls` / `role: "tool"` messages and back. The agent loop never knows which provider it talks to.
The adapter is tested against a local fake server (`openrouter_test.go`), not against the live API.

## Project phases

Each phase ends with a "done when". Tick it, then move on.

### Phase 0: Run it (15 min)
Run the three commands above. **Done when** you see `hidden pass 2/3`.

### Phase 1: Agent loop (1–2 h)
1. Read `internal/agent/loop.go` top to bottom.
2. Run `go run ./cmd/factory -task slugify` with your OpenRouter key.
3. Exercise: add a `run_tests` tool to `Workspace` so the agent can check itself before it stops.

**Done when** the real model passes `slugify` and you can explain the `StopReason != "tool_use"` line out loud.

### Phase 2: Gates (1–2 h)
1. Read `RunTask` and `Feedback` in `internal/factory/factory.go`.
2. Exercise: add a `fmt` gate (see the comment in `gates.go`: `gofmt -l` exits 0 even on failure).
3. Exercise: add a `race` gate: `go test -race ./...`.

**Done when** a unit test proves your fmt gate fails on an unformatted file.

### Phase 3: Evals (2–3 h)
1. `go run ./cmd/evals -label baseline` with the real model.
2. Add 2 tasks of your own, each with a sealed test that checks edge cases.
3. Change ONE thing (the `CoderSystem` prompt, or `FACTORY_MODEL`). Run `-label prompt-v2`.
4. Run each config 3 times. Models are noisy; one run proves nothing.

**Done when** `results.jsonl` has both labels and you can say which one wins on hidden pass, then tokens.

### Phase 4: Multi-agent orchestration (3–4 h)
1. Reviewer agent: after gates pass, a second agent with a different system prompt and only `list_files` + `read_file` answers `APPROVE` or `REJECT: reasons`. A reject goes back as feedback, like a failed gate.
2. Model routing: cheaper model writes code, stronger model reviews.
3. Re-run evals with `-label reviewer`.

**Done when** the eval numbers show whether the reviewer was worth its tokens.

### Phase 5: Make it a factory (half a day)
1. Trigger: read a GitHub issue with `gh issue view`, use its body as the spec.
2. Output: a branch plus `gh pr create`. The human gate is the PR review.
3. Budgets: stop on token or time limits (see the comment in `factory.go`).

**Done when** your factory opens one real PR on a toy repo.
