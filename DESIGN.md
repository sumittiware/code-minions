# Design

How code-minions is built: the module split, the core abstractions, the pipeline, and
the reasoning behind the choices that aren't obvious from the code.

## Goal

Given a repository, a base branch, and a natural-language request, autonomously
produce a pull request that satisfies it — working **test-first**, and using the
repository's own compiler and test suite as the verification loop.

## Why test-driven

An agent asked to "make the tests pass" has two ways to succeed: fix the code, or
weaken the test. The second is easier, and a model will take it. Test-driven
development is the structural answer, because it produces an artifact that is
verifiable *before* the implementation exists:

1. Decide what observable behavior is missing, and express it as a test.
2. **Prove the test fails.** This is the load-bearing step. A test that passes before
   any implementation exists asserts nothing, and a pull request built on one
   demonstrates nothing.
3. Write the minimum code that makes it pass.

Step 2 is a deterministic check — run the suite, require failure — which makes it a
natural node in the existing blueprint model. It converts "trust the model wrote a
meaningful test" into a mechanical gate the model cannot talk its way past.

The pipeline is always test-driven; there is no second mode. The tradeoff is stated in
[Known gaps](#known-gaps): a mechanical change has no failing test to write, and fails
with an explicit message rather than being silently waved through.

## Module split

Two Go modules joined by [go.work](go.work):

- **`minioncore`** — agent-framework primitives with no knowledge of "code" or "tests":
  - `workflow/` — graph executor (nodes + transitions + middleware) and graph validation
  - `tools/` — tool registry with a capability/policy gate
  - `sandbox/` — per-task workspaces and pluggable command runners
  - `patchanalyzer/` — unified diff → file/line-change stats
  - `llm/` — a one-method `Client` interface, so nothing else depends on a provider SDK
- **`code-minions`** — the application built on top

The split keeps policy and execution mechanics separate from this particular
pipeline. The capability model is the part most worth preserving as the pipeline grows.

## Core concepts

### Blueprint-style graph

The pipeline is data, not code: [configs/code-minion.json](code-minions/configs/code-minion.json)
declares nodes and their transitions, and [BuildEngine](minioncore/workflow/builder.go)
wires ids to `Node` implementations via a registry. Changing the pipeline shape is a
JSON edit plus registering any new node type.

Nodes are one of two kinds, and the distinction is the central design idea:

| Kind | Nodes | Why |
|---|---|---|
| Deterministic | `setup_workspace`, `clone_repo`, `build_context_for_change`, `verify_red`, `build_check`, `run_tests`, `raise_pr` | Same input → same output. Cheap, reproducible, no tokens. |
| Agentic | `planner`, `write_tests`, `engineer`, `code_repair`, `write_pr_description` | Require judgement: specifying behavior, authoring tests, writing code, diagnosing a failure, explaining a change. |

### The red phase

`write_tests` (agentic) authors tests from the plan; `verify_red` (deterministic) runs
the suite and requires it to fail. Only a confirmed failure unlocks `engineer` — the
graph has no other edge into it, and a test asserts that
([codeflow_test.go](code-minions/internal/codeflow/codeflow_test.go)).

`verify_red` has to distinguish two kinds of failure, because both exit non-zero:

- **Valid red** — the behavior is missing or wrong: `undefined: Subtract` (in Go, a
  test referencing a not-yet-written function is a compile error, and that is the
  normal red state), `--- FAIL:`, a missing method, a signature mismatch, a panic.
- **Invalid test** — the test code itself is broken: a syntax error, an unused import
  or variable, a redeclaration, the wrong package clause. Accepting these as red would
  send the implementation phase off to satisfy a test that cannot compile for reasons
  unrelated to the behavior.

Invalid signals are checked first, since a broken file can also emit a valid-looking
one. An unrecognized failure defaults to valid red: the green phase re-runs the tests
anyway, so a false accept is caught downstream, whereas a false reject would strand
legitimate failures that simply word themselves differently.

Two independent loop budgets exist because both loops can run in one task:
`agent.max_test_iterations` bounds red-phase re-authoring (`State.Context`
`test_attempts`), and `agent.max_repair_iterations` bounds green-phase repair
(`State.RetryCount`). A rejected red attempt is fed the reason on retry rather than
re-rolled blindly.

### Test tampering

Editing tests during the implementation phase is **permitted but recorded**. Every
patch's touched files are partitioned by
[patchutil.PartitionTestFiles](code-minions/internal/patchutil/testfile.go); a test file
changed during the green phase is appended to `impl_touched_test_files`, logged, and
rendered into the PR body under an explicit "Review the test changes carefully"
warning.

This is a deliberate choice of visibility over prevention. A hard block (splitting
`apply_patch` into test-only and source-only capabilities) would make the failure mode
impossible, at the cost of blocking legitimate corrections to a genuinely bad test. The
current design keeps the escape hatch and makes abuse of it obvious to the reviewer —
but it does rely on review actually happening.

Confining the LLM to steps that genuinely need judgement is what keeps runs cheap and
debuggable. Git operations, compilation, and test execution have exactly correct
implementations already; handing them to a model only adds failure modes.

`BuildEngine` validates the whole graph up front — every declared node registered,
every transition target declared, start node present. These are configuration errors,
and catching them at boot beats discovering them mid-run after a repo has been cloned.

### Execution model

`Engine.Run` walks one node at a time: run the node through the middleware chain,
then follow `OnFailure` on error or `Next`/`OnSuccess` otherwise, stopping when there
is no next node. There is no parallelism — the pipeline is inherently sequential.

`State` carries the task id, retry counters, and a `Context` bag nodes use to pass
data forward (`plan`, `patch`, `test_output`, `pr_url`). Reads go through checked
accessors (`State.String`, `RequireString`, `Bool`) rather than type assertions: the
bag is untyped and written by many nodes, and a bare `Context[k].(string)` panics on a
missing key — fatal in a worker goroutine.

### Three kinds of retry

These are separate mechanisms and conflating them causes real waste:

1. **Transient retry** — `RetryMiddleware(n, skip...)` re-runs a single node after an
   incidental failure (a flaky exec, a blip). `verify_red`, `build_check`, `run_tests`,
   `code_repair`, and `write_tests` are explicitly **excluded**: their failure is a
   verification result, and re-running them against an unchanged tree burns a full
   cycle to reach the same answer. `verify_red` is excluded for the mirror-image
   reason — its "failure" means the test did *not* fail, which re-running cannot change.
2. **Red-phase re-authoring** — `verify_red → write_tests`, bounded by
   `agent.max_test_iterations`. Changes the test between attempts.
3. **Green-phase repair** — `code_repair ↔ build_check ↔ run_tests`, bounded by
   `agent.max_repair_iterations`. Changes the implementation between attempts.

### Tool system and capability policy

A `Tool` is `Name()` + `RequiredCapability()` + `Execute()`. The `Executor` resolves a
tool by name, checks `policy.Can(currentNode, tool.RequiredCapability())`, and only
then runs it.

The policy is keyed by **node name**, because `Executor.Run` is called with
`state.CurrentNode`. A grant recorded under any other key silently denies the call at
run time, which is invisible until that node runs — so
[codeflow.NodePolicy](code-minions/internal/codeflow/nodes.go) is paired with a test
asserting every node/tool pair the pipeline actually uses is permitted, and that an
ungranted pair is still denied.

### Sandboxing

`sandbox.Runner` abstracts command execution:

```go
type Runner interface { Exec(ctx, ExecRequest) (ExecResult, error) }
```

A command that runs to completion with a non-zero status is a **successful Exec with a
non-zero ExitCode**, not an error. Callers decide what that means — `go test` exiting 1
means tests failed; `grep` exiting 1 means no matches, which is not a failure at all.

Two implementations, split by trust rather than uniformly:

- **`DockerRunner`** — for `build_check`, `run_tests`, `search_code`. These execute
  repository code and model-authored patches, i.e. arbitrary code. It runs in a
  throwaway container with `--network=none`, `--cap-drop=ALL`,
  `--security-opt=no-new-privileges`, memory/CPU/pids limits, running as the invoking
  user, with only the workspace bind-mounted. A named volume caches the Go module
  directory so dependencies aren't refetched every run.
- **`HostRunner`** — for `git clone`/`push`, which need network and credentials and
  whose argv is fully controlled here.

**Accepted tradeoff:** a malicious git hook in a cloned repo would run on the host,
since clone is host-side. The code we deliberately execute — the patch and the test
suite — is contained, which is the dominant risk. Closing the remaining gap means
cloning inside the container too, and is worth doing before running against untrusted
repositories.

Each task gets `<base>/<taskID>/`, with the repo checked out into a `repo/`
subdirectory so logs can live alongside it without `git clone` refusing a non-empty
destination.

### Patch application

Patch application is delegated to `git apply` (`--check` first, so a rejected patch
leaves the tree untouched). A diff applier must handle hunk context matching, offset
drift across hunks, renames, and file creation/deletion; getting any of it subtly
wrong silently corrupts the tree. This is a deterministic step, so it uses the tool
that is already correct.

Before anything is written, [patchutil.Extract](code-minions/internal/patchutil/patch.go)
unwraps the markdown fences and prose models add despite instructions, and
[apply_patch](code-minions/internal/codetools/apply_patch.go) enforces path and size
policy. Path confinement uses `filepath.Rel`, not a string prefix compare — the latter
accepts `/tmp/ws-evil` for a workspace of `/tmp/ws`. Symlinked parents are resolved on
both sides before comparison, because the workspace root itself often sits behind a
symlink (macOS `/var` → `/private/var`).

### Context and prompts

[contextbuilder](code-minions/internal/contextbuilder/builder.go) assembles the repo
tree, the failure output, and up to five file snippets. Candidate files come first
from paths named in compiler/test output — the highest-signal source available — and
only then from a keyword search. The user's original request is threaded into every
prompt; a repair prompt built from test output alone has no statement of intent.

### Persistence and observability

Tasks live in SQLite ([storage/sqlite.go](code-minions/internal/storage/sqlite.go), the
pure-Go `modernc.org/sqlite` driver, so no cgo and the binary stays static). Status is
written back as a run advances — `RUNNING` on pickup, `CurrentNode` per node via
middleware, and the terminal status with PR URL or failure reason — so progress
survives a restart and is visible through the API.

[agentlog](code-minions/internal/agentlog/logger.go) appends JSONL per run
(`agent_logs`, `patch_history` with diff stats, `test_history`) into the workspace, and
`GET /tasks/{id}/logs` serves it. This is the minimum a reviewer needs to judge an
agent-authored PR without re-deriving what happened from the diff.

A successful run's workspace is deleted; a failed one is retained when
`sandbox.retain_failed` is set, since its logs and partial tree are the only record of
what went wrong.

### Failure isolation

Each task runs in a worker goroutine with `recover()` at the top. An unrecovered panic
in any node would otherwise take down the server and every other in-flight task; now it
fails exactly one task, with the reason recorded.

## Toolchain abstraction

Every language-specific decision — the build/test commands, the container image, and
how to tell a genuine test failure from a broken test file — lives in one place:
[internal/toolchain](code-minions/internal/toolchain). Everything else in the
pipeline (the graph, the tools, the capability policy, the storage layer) is
language-agnostic; before this abstraction existed, that coupling was spread across
six different files, each hardcoding Go.

A `Toolchain` is data, not an interface implementation, resolved against a specific
repository (some fields — which install command, which test runner — depend on what
the repo actually contains):

```go
type Toolchain struct {
    Name, Language, Image string
    Install, PreCheck, Test []string // argv; Install runs with network, the rest don't
    Env []string
    fileRef *regexp.Regexp          // extracts file paths from failure output
    invalidRed, validRed []signal   // red-phase classification
}
```

A `Registry` resolves a checked-out repository to a `Toolchain` by marker file —
**first match wins**, in registry order, so a polyglot repository resolves
deterministically rather than by map iteration. Two new deterministic nodes make the
decision explicit and early:

```
clone_repo → detect_toolchain → install_deps → build_context_for_change → …
```

`detect_toolchain` inspects marker files and publishes the toolchain name, language,
and test-file convention into workflow state. `install_deps` is the **only** step in
the entire pipeline granted network access — dependency resolution genuinely needs
it, and isolating that need to one step is what lets the build, test, and repair
steps stay offline even though they execute a patch and a test suite the model wrote.
It's a no-op for Go (`go test` resolves modules itself) and passes through cleanly.

Tools never receive argv from a model: `run_tests`/`build_check`/`install_deps` take
a toolchain *name* from state and resolve the actual command from the registry they
hold. That keeps the capability model meaningful — `run_tests` remains "run this
repo's tests," not "run this command" — regardless of which language is in play.

### Go and Python

Go relocated unchanged (`go build`/`go test`, no install step). Python is genuinely
different in the ways that mattered for this design, not incidentally:

- **No compile step.** `build_check` runs `python3 -m compileall -q .` instead — a
  syntax check, the closest true analogue to "does it compile" a language without a
  compiler has.
- **Needs installed dependencies to run at all.** `install_deps` resolves
  `pip install --user -r requirements.txt` or `-e .` depending on what the repo
  declares, or is a no-op if neither is present. `--user` is required, not stylistic:
  the sandbox runs as the invoking user, and with `HOME` pointed at the workspace,
  `--user` installs where the later offline test run can still see it — that's what
  makes "install with network, then test offline" actually work.
- **A missing function is a runtime error, not a compile error.** `NameError`,
  `AttributeError`, and `ImportError` are exactly the shape of a genuinely broken
  test. This is the honest tradeoff: the red-phase guarantee (see
  [Why test-driven](#why-test-driven)) is real for Go and weaker for Python. An
  unrecognized `ModuleNotFoundError` after `install_deps` has already run is read as
  valid red rather than an environment problem, since the alternative — treating it
  as invalid — would incorrectly reject a legitimate "the module doesn't exist yet"
  state on every new-file scenario.
- **`python`, not guaranteed.** Every command uses `python3` (via `python3 -m pip`,
  `python3 -m pytest`, etc.), never a bare `python`/`pip`. PEP 394 does not guarantee
  those names exist — confirmed while building the Python e2e test, which runs on
  the host and has only `python3` on `PATH` here.

Adding a third language is a new `definition` in
[registry.go](code-minions/internal/toolchain/registry.go); nothing in the graph,
nodes, or tools changes.

## Configuration

See [configs/config.sample.yaml](code-minions/configs/config.sample.yaml). All values
have defaults; `Validate` rejects unknown driver names at boot. `OPENAI_API_KEY` and
`GIT_TOKEN` override the file.

Two settings deserve attention before real use:

- `sandbox.driver` — `host` runs untrusted repository code with this process's
  privileges. It logs a warning at boot and is for local development only.
- `git.allowed_repos` — empty means any repository. An agent holding a push credential
  should not be pointable at arbitrary remotes.

## Testing strategy

- **Unit** — patch extraction, repo URL parsing, path confinement, path policy, config
  allowlisting, retry middleware, graph validation, toolchain detection and per-repo
  resolution, red-phase classification for both languages.
- **Contract** — the registered tool set and its capabilities are pinned by a test, and
  mirrored by the policy test's probes, so a capability change fails loudly.
- **End-to-end** — the real graph, real tools, a real git repository, and a scripted
  LLM, with only push and PR creation faked.
  [pipeline_test.go](code-minions/internal/e2e/pipeline_test.go) (Go) uses a genuinely
  absent function, so the authored test fails to compile — the actual Go red state —
  and covers the happy path, a vacuous test being rejected and rewritten, a
  never-failing test exhausting its budget with no PR, and a model that neuters the
  test instead of implementing being flagged in the PR body.
  [python_pipeline_test.go](code-minions/internal/e2e/python_pipeline_test.go) is the
  real proof of the toolchain abstraction: the same graph and node code drives a
  Python repository through `HostRunner` — no Docker, no network — detecting the
  language, skipping installation (no dependency declared), running the `compileall`
  pre-check, and classifying an `ImportError` as valid red.

## Why a custom framework rather than LangGraph/CrewAI/AutoGen

This project deliberately has no external agent-orchestration dependency. The team is
Go-only, and the pipeline needed — sequential steps, two conditional branches, one
bounded repair loop — is comfortably expressed by the small engine in
`minioncore/workflow`. Every mainstream framework is Python/TypeScript-first, so
adopting one means either a rewrite in another language or a cross-language sidecar.

That calculus changes if a real requirement appears that this engine cannot express:
parallel branches, durable checkpoint/replay across process restarts, or genuine
multi-agent critique rather than sequential hand-off. Absent one of those, the
custom engine is the cheaper option.

## Known gaps

- **TDD is always on, with no escape hatch.** A mechanical change (dependency bump,
  rename, mass refactor) has no meaningful failing test to author, so it will exhaust
  `max_test_iterations` and fail — with an error naming that as the likely cause, but
  fail nonetheless. These are exactly the tasks Stripe's minions handle in volume. The
  fix is a second graph without the red phase, selected per task; the graph is already
  just data, so this is cheap when it's wanted.
- **Test tampering is visible, not prevented.** See Test tampering above; the guarantee
  depends on a reviewer reading the warning.
- **Clone runs on the host**, so a malicious git hook is not contained (see
  Sandboxing).
- **Single-repo scope per task** — no cross-repo or dependency-graph awareness.
- **No selective test election** — the full suite runs every time (`go test ./...`,
  `pytest`/`unittest discover`), which will not scale to a large monorepo.
- **Two languages, repo-root detection only.** Go and Python are implemented; adding
  another is a `definition` entry (see [Toolchain abstraction](#toolchain-abstraction)),
  but a polyglot monorepo resolves to a single language at the repo root rather than
  per directory.
- **Python's red-phase guarantee is weaker than Go's** — a missing function is a
  runtime error there, not a compile error, so it's shaped like a broken test rather
  than structurally distinct. Documented in
  [Toolchain abstraction](#toolchain-abstraction), not silently accepted.
- **In-memory queue loses work on restart** when `queue.driver: memory`; Redis is the
  durable option.
