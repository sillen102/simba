# AGENTS.md

Instructions for AI coding agents working in this repository.

## Tooling

All tools are pinned in `mise.toml`. Run them through mise (`mise exec -- <tool>` or an activated mise shell) so the pinned versions are used.

The repo is a Go workspace (`go.work`) with separate modules: `.` (root), `telemetry`, `websocket` and `examples`. Run gremlins and go-crap from inside each module you changed. Running go-crap from the repo root on nested-module packages reports their coverage wrongly (often 0%).

## Required checks for every code change

Every change to Go code must pass all of these before it is done:

1. `mise run format`
2. `mise run lint`
3. `mise run test`
4. CRAP analysis with go-crap (see below)
5. Mutation testing with gremlins (see below)

Do not skip CRAP or mutation testing, even for small changes.

## Scope runs to your changes

Do not run go-crap or gremlins on the whole project for every change. Scope both to what changed since `main`: committed work on your branch plus uncommitted edits. (On `main` itself, that means just the uncommitted edits.)

Neither tool sees new untracked files. Before running them, mark new files with `git add -N <file>` (intent-to-add: stages no content and creates no commit).

## CRAP analysis (go-crap)

Use `go-crap` to check that changed functions are not too complex for their test coverage. go-crap has no diff mode, so scan only the packages that contain changed `.go` files. Run this from inside each module you changed (the `grep` keeps the root module's run out of the nested modules):

```sh
pkgs=$( { git diff --name-only --relative --merge-base main -- '*.go'; git ls-files --others --exclude-standard -- '*.go'; } \
  | grep -vE '^(telemetry|websocket|examples)/' | xargs -n1 dirname | sort -u | sed 's|^|./|')
[ -n "$pkgs" ] && go-crap scan $pkgs
```

- The default threshold is 30. Any function you add or change must score at or below it.
- The scan covers whole packages, so it also lists functions you did not touch. Only functions you added or changed are your responsibility.
- If a function is above the threshold, fix it by adding tests or simplifying the function. Do not raise the threshold or add excludes to make it pass.
- To feed mutation results into the CRAP report, pass the gremlins JSON report: `go-crap scan $pkgs --mutation-report <gremlins-report.json>`.

## Mutation testing (gremlins)

Use `gremlins` to check that the tests actually catch changes in behaviour.

Always scope gremlins to your changes with `--diff main`. Gremlins then mutates only lines changed since the merge base with `main`, uncommitted edits included. Run it from inside each module you changed:

```sh
export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=diff.relative GIT_CONFIG_VALUE_0=true
gremlins unleash . --diff main --timeout-coefficient 60                              # changed code only
gremlins unleash . --diff main --timeout-coefficient 60 -o /tmp/gremlins-report.json # with machine-readable report
```

- Always pass `--timeout-coefficient 60`. Gremlins sets each mutant's timeout to the coverage run's time multiplied by this number. The coverage run often comes from Go's test cache and takes well under a second, while every mutant has to be recompiled, so the default (3) marks hundreds of mutants `TIMED OUT` without their tests ever finishing. Neither `.gremlins.yaml` nor the `GREMLINS_*` environment variables take effect for this setting; only the flag does.
- The `GIT_CONFIG_*` variables turn on git's `diff.relative`. Without them, gremlins matches git's repo-root paths against module-relative paths, so in `telemetry`, `websocket` and `examples` it mutates the wrong lines (for example, root `handler.go` changes land on `websocket/handler.go`).
- In the root module, also pass `-E '^(telemetry|websocket|examples)/'`. Otherwise gremlins also mutates the nested modules' files, which the root module's tests can't cover, and reports them as `NOT COVERED`. This exclude is required, so the "no excludes" rule below doesn't apply to it.

- To iterate on one package without `--diff` (for example, after adding tests for code that hasn't changed), pass its folder: `gremlins unleash ./simbaErrors --timeout-coefficient 60`. For the root package's own files only, use `gremlins unleash . -E '/'`.

Run gremlins on a whole module without `--diff` only when explicitly asked for a full run.

- Always use the gremlins tool to create and run mutants. **Never apply a mutant by hand by editing source code**, not even temporarily to "see if a test fails".
- Every `LIVED` mutant in code you added or changed must be killed by adding or improving tests.
- Mutants that are `NOT COVERED` in code you changed mean missing tests: add them.
- If a lived mutant is truly equivalent (no observable behaviour change), say so explicitly in your summary instead of hiding it.
- Do not lower thresholds or exclude files to make gremlins pass.
- Do not commit report files (`gremlins-report.json` and similar); write them to a temporary location.
