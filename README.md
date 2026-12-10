# minifactory

A software factory small enough to read in one sitting. Go, standard library only.

```
spec.md ──► agent loop ──► gates ──► pass? ──► sealed evals ──► score
               ▲             │ fail
               └─ feedback ◄─┘
```

## Start here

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

| Loop                 | File                          | What it does                                                                   |
| -------------------- | ----------------------------- | ------------------------------------------------------------------------------ |
| 1. Agent loop        | `internal/agent/loop.go`      | model → tool → observe → repeat, until `end_turn` or `MaxTurns`                |
| Harness              | `internal/agent/workspace.go` | sandbox, path confinement, tests are read-only                                 |
| 2. Verification loop | `internal/factory/factory.go` | run gates, turn failures into feedback, retry up to `MaxAttempts`              |
| Gates                | `internal/gates/gates.go`     | build → vet → test, cheap first, stop at first failure                         |
| 4. Improvement loop  | `internal/evals/evals.go`     | run every task in parallel, score with sealed tests, append to `results.jsonl` |
| Model                | `internal/llm/`               | OpenRouter adapter over plain HTTP, plus a scripted `Fake`                     |

Loop 3 (event-driven: an issue or a cron triggers the factory).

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

**Done when** your factory opens one real PR on a toy repo.
