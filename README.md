# Code Minions (lite)

A Go-native autonomous coding agent that works **test-first**, across **Go and
Python** repositories. You give it a repo, a base branch, and a description of what
needs doing; it clones the repo in an isolated container, detects the language,
installs dependencies, plans the change as test cases, writes a failing test,
**proves the test fails**, then implements against it, self-repairs on failure, and
opens a pull request for human review.

The design follows the same shape as Stripe's ["minions"](https://stripe.dev/blog/minions-stripes-one-shot-end-to-end-coding-agents):
a workflow graph that interleaves **deterministic** nodes (clone, verify red, build,
test, commit, push) with **agentic** nodes (plan, write tests, implement, interpret
failures, write the PR description). Keeping the LLM confined to steps that genuinely
need judgement is what makes runs cheap, reproducible, and reviewable.

## Pipeline

```mermaid
flowchart LR
    A[setup_workspace] --> B[clone_repo]
    B --> T[detect_toolchain]
    T --> N[install_deps]
    N --> C[build_context_for_change]
    C --> D[planner]
    D --> W[write_tests]
    W --> V{verify_red}
    V -->|test does not fail| W
    V -->|red confirmed| E[engineer]
    E --> F{build_check}
    F -->|pass| G{run_tests}
    F -->|fail| R[code_repair]
    G -->|fail| R
    R --> F
    G -->|green| H[write_pr_description]
    H --> I[raise_pr]
```

**`detect_toolchain`** identifies the repository's language from marker files
(`go.mod` → Go, `requirements.txt`/`pyproject.toml`/`setup.py`/`setup.cfg`/`Pipfile` →
Python) and resolves everything language-specific from there: the container image,
the build/test commands, and how to tell a genuine test failure from a broken test
file. **`install_deps`** is the only step in the whole pipeline granted network
access — dependency installation genuinely needs it, and keeping it isolated to one
step is what lets every other step (including the test suite itself) stay offline.
It's a no-op for Go, which resolves modules as part of `go build`/`go test`.

**The red phase is the point.** `verify_red` is a deterministic gate: it runs the
suite *before* any implementation exists and requires it to fail. Without that gate an
agent can write a vacuous test, watch it pass, and produce a PR that demonstrates
nothing. A test that passes too early loops back to be strengthened (bounded by
`agent.max_test_iterations`).

It distinguishes a *legitimate* failure from a *broken* one. In Go, a test calling a
function that doesn't exist yet is a compile error — and that is the correct red state.
A syntax error, unused import, or wrong package name is not; those route back to be
rewritten. See [verify_red.go](code-minions/internal/codeflow/node/verify_red.go).

`build_check` then runs before the test suite so a patch that doesn't compile is
rejected in seconds rather than after a full test cycle. `code_repair` is bounded by
`agent.max_repair_iterations` — past a couple of attempts an LLM rarely converges, and
each attempt costs a full build-and-test cycle.

### When TDD doesn't fit

TDD mode is always on. A mechanical change with no meaningful test to write first —
a dependency bump, a rename, a mass refactor — cannot produce a failing test, so it
will exhaust `max_test_iterations` and fail with an error saying so explicitly. An
already-failing suite *does* count as valid red, so "fix the failing test in
internal/foo" works on the first pass.

### Adding a language

Every language-specific decision lives in one place:
[internal/toolchain](code-minions/internal/toolchain). Adding one is a new
`definition` (see [golang.go](code-minions/internal/toolchain/golang.go) or
[python.go](code-minions/internal/toolchain/python.go) as a template) registered in
[NewDefaultRegistry](code-minions/internal/toolchain/registry.go) — no changes to the
graph, nodes, or tools. Detection is **first-match-wins** in registry order, so a
polyglot repository resolves deterministically to whichever language's marker file
the registry checks first, rather than by map iteration.

**Go and Python differ in exactly the ways worth knowing about:**

- Go has no install step (`go test` resolves modules itself); Python's `install_deps`
  runs `pip` with network enabled when the repo declares a dependency (via
  `requirements.txt`, `pyproject.toml`, or `setup.py`), and is a no-op otherwise.
- Go's pre-check is `go build ./...`; Python has no compiler, so it's
  `python3 -m compileall` — a syntax check, not a type check.
- **The red-phase guarantee is weaker in Python.** In Go, calling a not-yet-written
  function is a compile error — an unambiguous, structural signal that the behavior
  is missing. In Python the same call is a *runtime* `NameError`/`ImportError`, shaped
  identically to a genuinely broken test. `install_deps` running first at least rules
  out "missing dependency" as the cause of an ambiguous `ModuleNotFoundError`, but the
  distinction is inherently softer than in a compiled language — documented in
  [DESIGN.md](DESIGN.md#toolchain-abstraction).

## Architecture

A Go workspace ([go.work](go.work)) with two modules:

- **`minioncore/`** — reusable agent-framework primitives with no knowledge of
  "code" or "tests": the workflow engine (nodes, transitions, middleware), a tool
  registry with a capability/policy gate, sandbox runners, and a patch analyzer.
- **`code-minions/`** — the application: HTTP API, task queue and store, the pipeline
  definition, and every tool/node specific to fixing code and opening PRs.

See [DESIGN.md](DESIGN.md) for the full writeup.

## Safety model

- **Untrusted code runs in a container.** A cloned repo's test suite and an
  LLM-authored patch are both arbitrary code. With `sandbox.driver: docker` they run
  in a throwaway container with `--network=none`, dropped capabilities, no
  new privileges, and resource limits — nothing but the workspace is visible.
- **Tools are capability-gated per node.** A node can only call tools whose
  capability it has been granted ([codeflow.NodePolicy](code-minions/internal/codeflow/nodes.go)),
  so e.g. `planner` cannot write files or open a PR.
- **Test tampering is recorded and disclosed.** The classic failure mode of agentic
  TDD is "fixing" a failing test by weakening it. Editing tests during the
  implementation phase is permitted — sometimes the first test really was wrong — but
  every such file is logged and called out in the PR body with an explicit warning, so
  a reviewer sees it rather than inferring it from the diff.
- **Patches are policed before they're applied.** Paths are confined to the
  workspace, and `.git/`, `.github/`, `configs/`, and key/credential files are
  rejected outright, as are patches exceeding the file/line caps.
- **Repositories are allowlisted.** `git.allowed_repos` gates which remotes a task
  may target, so a push credential can't be pointed anywhere.
- **Nothing is ever auto-merged.** Every run ends at a reviewable PR that discloses
  it was agent-generated. Human review is the gate.

## Getting started

### Prerequisites

- Go 1.25+
- Docker (for `sandbox.driver: docker`; use `host` for local dev without it)
- Redis (for `queue.driver: redis`; use `memory` for a single process)
- `git` on `PATH`; `python3` on `PATH` if running Python tasks with `sandbox.driver: host`
- An OpenAI API key, and a GitHub token with push + PR permission

### Configure

```bash
cp code-minions/configs/config.sample.yaml code-minions/configs/config.yaml
```

Secrets are better supplied by environment variable than written to the file — env
vars take precedence (see [config.go](code-minions/internal/config/config.go)):

| Env var          | Overrides     |
|------------------|---------------|
| `OPENAI_API_KEY` | `llm.api_key` |
| `GIT_TOKEN`      | `git.token`   |

Before pointing this at anything real, set `git.allowed_repos` to your own org.

### Run

```bash
cd code-minions && go run ./cmd/server
```

The server validates its whole configuration at boot — sandbox driver reachable,
workflow graph buildable, every node registered — so misconfiguration fails
immediately rather than on the first task.

### Submit a task

```bash
curl -X POST localhost:8080/tasks -H 'Content-Type: application/json' -d '{"repo":"https://github.com/you/your-repo","branch":"main","request":"fix the failing test in internal/foo"}'
```

### API

| Endpoint | Purpose |
|---|---|
| `POST /tasks` | Create and enqueue a task |
| `GET /tasks` | List recent tasks (`?limit=`) |
| `GET /tasks/{id}` | Status, current node, PR URL, failure reason |
| `GET /tasks/{id}/logs` | The run's own record: nodes entered, patches produced, test results |
| `GET /healthz` | Liveness |

## Project layout

```
go.work                              # workspace linking both modules
minioncore/                          # generic agent framework
  workflow/                          # engine, state, middleware, graph loader/validator
  tools/                             # registry, capability/policy model, executor
  sandbox/                           # workspaces + host/docker command runners
  patchanalyzer/                     # diff stats for logging
  llm/                               # provider-agnostic client interface
code-minions/
  cmd/server/                        # entrypoint and dependency wiring
  internal/api/                      # HTTP handlers
  internal/orchestrator/             # task lifecycle, worker pool, status persistence
  internal/codeflow/                 # node registration, capability policy
  internal/codeflow/node/            # the pipeline nodes
  internal/codetools/                # tools (git, patch, build, test, search, PR)
  internal/toolchain/                # per-language commands, images, red-phase rules
  internal/contextbuilder/           # prompt assembly from repo map + snippets
  internal/patchutil/                # extracts a diff from LLM output; test-file detection
  internal/github/                   # PR creation, repo URL parsing
  internal/storage/                  # SQLite + in-memory task stores
  internal/queue/                    # Redis + in-memory queues
  internal/agentlog/                 # JSONL run logs
  internal/e2e/                      # end-to-end pipeline tests
  configs/                           # config + pipeline graph definition
```

## Testing

```bash
cd code-minions && go test ./... && cd ../minioncore && go test ./...
```

The suite includes end-to-end tests that drive the real graph against a real git repo
with a scripted LLM. Only push and PR creation are faked. The Go suite
([pipeline_test.go](code-minions/internal/e2e/pipeline_test.go)) covers the four
behaviors that define the TDD guarantee:

| Test | Asserts |
|---|---|
| `TestTDDHappyPath` | Red runs before green; the test is written first and both files land on disk |
| `TestTDDRejectsVacuousTest` | A test that passes without implementation is rejected and rewritten |
| `TestTDDGivesUpWhenNoFailingTestPossible` | No PR is opened without a verified red phase, and the error explains why |
| `TestTDDSurfacesTestsModifiedWhileImplementing` | A model that neuters the test instead of implementing gets flagged in the PR body |

The Python suite ([python_pipeline_test.go](code-minions/internal/e2e/python_pipeline_test.go))
is the real proof of the toolchain abstraction — the same graph, tools, and node code
that drives Go drives a Python repository, exercised via `HostRunner` so it needs
neither Docker nor network: `TestPythonTDDHappyPath` runs a full detect → skip-install
→ red (`ImportError`) → green cycle to a PR, and `TestPythonBuildCheckCatchesSyntaxError`
proves the `compileall` pre-check actually rejects invalid Python.

Other notable regression guards, each pinning a bug that previously made the pipeline
unrunnable: the shipped graph builds with every node registered and no dangling
transitions; `detect_toolchain` precedes `install_deps` and nothing reaches the
implementation node except through `verify_red`; every node/tool pair passes the
capability policy; `git apply` handles a multi-hunk patch correctly; and workspace
path confinement rejects both `../` escapes and sibling directories sharing a name
prefix.

## Not yet built

Deliberately out of scope for this version: an MCP tool ecosystem, pre-warmed
sandbox pools, multiple LLM providers, Slack/ticket triggers, and selective test
election. These matter at Stripe's volume (~1,300 PRs/week) but none of them blocks
running single tasks well.
