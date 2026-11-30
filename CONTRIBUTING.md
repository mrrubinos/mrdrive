# Contributing to mrdrive

Humans and coding agents follow the same rules.

## Project

mrdrive keeps local directories in two-way sync with Google Drive. It is
written in Go and embeds rclone bisync. The flake builds the binaries and
exports a Home Manager module. [AGENTS.md](AGENTS.md) describes the layout
and the invariants that a change must keep.

### Verification

Run these commands in this order. Each one must pass before a change is
complete.

```sh
gofumpt -l .
go vet ./...
golangci-lint run
go test -race -count=1 ./...
nix fmt
nix build
nix flake check
```

`nix build` runs the test suite again in the Nix sandbox. `nix flake check`
evaluates the Home Manager module against Home Manager.

The tests sync two local directories. They do not need network access or a
Drive account. A change to the remote change detection also needs a test
against a scratch Drive folder, because only Drive sends change
notifications.

### Dependencies

A change to `go.mod` or `go.sum` also changes `vendorHash` in `flake.nix`.
To get the new value, do these steps:

1. Set `vendorHash` to `pkgs.lib.fakeHash`.
2. Run `nix build`.
3. Copy the `got:` hash from the error into `vendorHash`.

## License

Every contribution is licensed under the license of the repository, in
`LICENSE` at the root. Submitting a change is agreement to that license.

- Do not add a license header to a file unless the repository already puts
  one in every file. Then copy the existing header exactly.
- Do not copy code from another project unless its license is compatible
  with the license of this repository, and say where it came from in the
  commit body.
- When the repository requires a Developer Certificate of Origin, sign each
  commit with `git commit -s`. Only a person certifies the DCO. A tool never
  adds `Signed-off-by`.
- Do not change `LICENSE`, and do not add a second license, without an
  issue that decides it.

## Contributions with AI tools

You can use AI tools for any part of the work. The result must meet every
rule in this document, the same as work written by hand. These rules exist
for two reasons. Respect: the people who review your work must not spend
their time on output that you did not read. Accountability: a tool cannot
be held accountable for what it generates. The person who submits it can,
and is.

### Review before you submit

- Do not open a pull request, request a review, commit, or send to anyone
  content that a tool generated and that you did not review with care. This
  covers code, tests, documentation, commit messages, pull request comments
  and chat messages. If you do not review your own work, do not expect
  others to review it for you.
- You must understand every line you submit, and you must be able to
  explain it without the tool. The engineering and design decisions in a
  change are yours. You own their consequences.
- AI assistance is assumed and needs no label. A translation that a
  speaker of the target language did not review carries the line
  "Translated from <language> using AI" at the top of a message or at the
  foot of a document.
- Do not add `Signed-off-by` from a tool. Only a person certifies a
  Developer Certificate of Origin.

### What to check in generated code

Tools make the same mistakes again and again. Check each of these before a
review:

- The code follows the architecture and the style rules of this
  repository.
- The code reuses the functions, modules and libraries that exist. Tools
  ignore what exists and write a second copy. A second copy is not
  accepted.
- The tests and the implementation of a component change in separate
  steps. Write the failing test first. Never let a tool edit a test so
  that an implementation passes.
- The code has no comments in function bodies and no commented-out code.
  Tools flood code with both. Delete them.
- Documentation and messages are short. Tools write long. Cut everything
  that carries no fact.

### Validation is deterministic

Style, format and rule checks run as scripts, in CI and in hooks, not as an
agent that reviews its own output. A tool can help to write those scripts.
The scripts then run without it.

Prefer a deterministic generator from a specification, for example an
OpenAPI generator, over code that a tool writes by hand from the same
specification.

### Unsupervised generation

Code generated without review is not accepted in this repository.

## Engineering Discipline

Language-agnostic working principles. Language-specific style lives in the
language section.

### Core Beliefs

- Incremental progress over big bangs: small changes that compile and pass tests.
- Study project conventions and patterns before implementing.
- Pragmatic over dogmatic: adapt to project reality.
- Clear intent over clever code: be boring and obvious.
- Design for failure: assume things will break, make recovery cheap.

### Dependencies

Do not add, remove, or bump a dependency in the manifest or the lock file
of the project without agreement first. Name the dependency, say what it
buys, and say what the standard library alternative costs, then get
agreement before you add it.

### When Stuck (After 3 Attempts)

Maximum 3 attempts per issue, then STOP.

1. Document what failed (exact errors, logs, stack traces).
2. Research alternatives (official docs, source, issue trackers).
3. Question fundamentals (are the assumptions correct?).
4. Try a different angle (different abstraction, different boundary).

### Decision Framework

When multiple valid approaches exist, choose based on:

1. Simplicity: is this the simplest solution that works?
2. Fault tolerance: how does this fail and recover?
3. Testability: can this be verified automatically?
4. Performance: will this scale under realistic load?
5. Readability: will someone understand this in 6 months?
6. Consistency: does this match existing project patterns?

### Disagreement

If an instruction is wrong or based on a false premise, say so plainly before
doing anything. Being accommodating about a bad plan is worse than being
blunt. State the problem, state the alternative, then follow the decision.

Do not claim something works when you have not verified it. Do not describe
untested code as tested. Uncertainty stated up front costs a sentence;
uncertainty discovered later costs an afternoon.

### Result Discipline

Every call that can fail returns something the caller inspects. Discarding a
result to quiet the compiler hides today's failure and silences tomorrow's
change of return type.

- Match the result. Never drop it with `_`, `ignore`, or an unused binding.
- When a call returns one uninteresting value, match it exactly. The
  language section shows the form.
- When a call returns several shapes and the caller does not care which, route
  it through a small helper that names every variant, returns unit, and logs
  the ones worth watching. Every branch is then a deliberate decision, and a
  new variant breaks the build instead of vanishing.
- Never add a catch-all branch to a match over a closed set of values. An
  unmatched value must fail loudly. The compiler doing exhaustiveness checking
  is the cheapest reviewer you have.

The per-language forms are in the language section.

### Testing

- Aim for high, meaningful coverage (not coverage theatre).
- Test behavior at boundaries, not implementation details.
- Prefer real components over mocks where practical.
- Tests must be deterministic (handle async and time explicitly).
- Write the failing test first when fixing bugs.

### Test Conduct

Tests are the specification. Do not edit the specification to match broken
code. Not allowed, ever:

- Deleting a failing test.
- Marking a test skipped or pending, or commenting it out.
- Weakening an assertion to whatever the code now returns.
- Replacing a real call with a mock so the assertion stops exercising the code
  under test.
- Widening a pattern in a test to accept the new output.
- Serialising a suite to hide a race instead of fixing the race.

If a test fails, either the code is wrong or the test encodes an expectation
that is no longer correct. Say which one you believe it is and why, then wait
if the answer is the second.

A new test must fail before the fix and pass after it. If you cannot make it
fail against the unfixed code, it is not testing the fix. Prefer one property
that covers the space over five examples that cover five points in it,
wherever the invariant is expressible.

### Verification

Run the checks before claiming work is done. Report the actual result, not
the expected one. At minimum: the formatter, the compiler with warnings as
errors, and the tests covering what you touched. Run the slow whole-program
analysis when you changed a type, a record, or a return shape.

The per-language command lists are in the language section.
When a project has no language rule, take the commands from its `AGENTS.md`,
and ask when it has none.

If a check fails and you cannot fix it, say which check failed and what the
error was. Do not report completion with a failing check. Never say "this
should work", "this will now pass", or "tests are passing" unless you ran them
and read the output.

### Definition of Done

Code compiles with no warnings. Static analysis and type checks pass. Tests
written and passing. Code formatted with the project's formatter. No TODOs
without an issue reference. The pull request description explains the why.
Implementation matches the agreed plan.

### Process

1. Understand: read the existing code and tests.
2. Spec: write types and signatures first where the language supports it.
3. Test: write the failing test (red).
4. Implement: minimal code to pass (green).
5. Refactor: clean up with tests green.
6. Format and lint: run the project's formatter and linter.
7. Commit: one logical change, in the format of the "Commits" section.

## Commits

### Message format

Subject line: `<type>: <subject>`, imperative mood, under 72 characters, no
trailing period.

```
feat: move connection tracking out of the supervisor
```

The subject after the prefix is imperative, as if completing "this commit
will ...". Not `feat: moved`, not `feat: moves`.

Conventional-commit prefixes are required: `feat`, `fix`, `chore`, `docs`,
`refactor`, `test`, `perf`, `build`, `ci`. A scope in parentheses is fine
when it adds information: `fix(supervisor): ...`.

Prefer a commit message of the subject line alone. The why and the context
go in the pull request description. That prose follows
the "Simple English (ASD-STE100)" section. A body is the exception, for a fact
that must stay in the history, such as the source of copied code
(the "License" section).

### One change per commit

One logical change per commit. A bug fix is one commit. A feature is one
commit. Two features are two commits. Each commit compiles and passes the
tests on its own, so that `git bisect` always lands on a working tree.
Split a preparatory refactor from the change that needs it.

### Not allowed

- Bullet lists enumerating every file touched.
- `Co-Authored-By` trailers and `Generated with` footers. Add nothing to the
  trailer block that was not asked for.
- Emoji, and ticket numbers unless the repository already uses them. Match
  the existing log.
- Restating the diff in prose.
- Mentioning the conversation, the request, or the tooling that produced
  the change.

### Git conduct

- Never amend, rebase or force-push a commit that is already pushed.
- Never add files to a commit that are outside the change. Check
  `git status` before staging and stage paths explicitly rather than using
  `git add -A`.
- Never modify `.gitignore` to make an unwanted file disappear from
  `git status`.

Before committing, read the diff. If it contains a change you cannot
explain in terms of the change you are making, take it out.

## Code Comments

No comments inside function bodies. Naming and structure carry the meaning.

Applies to every source file, and to configuration files written in a
programming language. Documentation files under `docs/` and `README` files
follow the "Project Documentation" section instead.

### Allowed

- Type and contract declarations of the language: specs, types, callbacks,
  interface signatures. The language section lists them.
- Documentation attributes of the language, and file headers.
- Doctests inside documentation attributes, where the language has them.
  These are executable tests, not comments. Never strip them.
- Tool pragmas, which are not comments even though they look like one:
  formatter and linter directives, compiler attributes, shebangs. The
  language section lists them.
- One WHY comment per function body, one line, for a constraint,
  invariant, or workaround that would surprise a reader. The bar is
  "someone would otherwise delete this line as dead weight".

Public functions in library code get a documentation attribute. Its absence
on an exported function is a defect, not a style choice.

### Not allowed

- Inline comments restating the next line.
- More than one comment inside a single function body.
- Section dividers: `%% --- helpers ---`, `# ====`.
- `TODO` or `FIXME` without an issue reference in the same line.
- Commented-out code. Delete it.
- Comments referencing the current task, PR, caller, or conversation.
- Comments explaining that a comment was removed.

### Editing existing code

Remove violating comments on lines you are already touching. Do not sweep
files you were not asked to change.

## Project Documentation

Document the system as it is now, declaratively. Describe architecture the
same way as any other feature: what exists, how it fits together, how to
use it. Present tense, current state only. Write as if the docs had always
described this reality.

### Allowed

- Present-tense description of components, data flow, interfaces, and
  commands as they currently work.
- Constraints and invariants that hold now. A standing "X must match Y" is
  current state, not a decision narrative.
- One short WHY for a non-obvious constraint or workaround.
- Version and platform requirements: "Requires OTP 27", "Postgres 16 for
  the `MERGE` path". These are current state.
- Deprecation of an API that carries `@deprecated` in the source. Docs
  match reality. What is banned is speculative deprecation, not factual.

### Not allowed

- Decision narrative: "we chose X over Y", "originally A, then B".
- Dates, "as of <date>", version-of-the-week framing.
- References to plans, roadmaps, tickets, PRs, or RFCs.
- Transitional status: "in progress", "being removed", "deprecated soon",
  "temporary", "WIP", "TODO".
- Changelog or history prose. Git and CHANGELOG own history.
- Future intent: "we will", "planned", "eventually".

### Files

Update existing files. Do not create new documentation files unless asked.
No `IMPLEMENTATION_SUMMARY.md`, `MIGRATION_NOTES.md`, `ARCHITECTURE_V2.md`,
or any file whose purpose is to narrate work that was just done.

Keep each file under 300 lines. If a document outgrows that, the system
probably needs splitting, not the document.

### Editing

Rewrite the affected section to describe the new reality cleanly. Delete
superseded prose rather than appending "now changed to...". Do not narrate
the edit. Do not rewrite sections you were not asked to touch.

## Writing Style

Applies to everything: chat and review messages, code comments,
docstrings, markdown docs, commit messages, PR bodies.

### Technical prose

Markdown docs, READMEs, doc attributes, error messages, release notes,
and commit or PR bodies additionally follow the "Simple English (ASD-STE100)" section.
Chat replies keep the register below, plus two STE habits: prefer
"must", "can", and "will" over hedging modals (should, would, may,
might, could), and keep sentences under 20 words.

### Hard bans

Never, in any context:

- Em dash (U+2014) and horizontal bar (U+2015). Use commas, periods, or
  parentheses.
- Emoji. Includes tick marks and crosses used as status glyphs.
- delve, tapestry, multifaceted, testament, cutting-edge, revolutionary,
  game-changer, seamless.

### Soft bans

Avoid as filler. Fine when the word is literally accurate and no plainer
word fits.

- crucial, navigate, leverage, robust, landscape, unlock, harness
- Prefer: important, move between, use, reliable, area

### Structural patterns to avoid

These matter more than word choice.

- Rule of three. Do not pad a list to three items for rhythm.
- Bullets where every line is `**Label:** explanation`. Use prose or plain
  bullets.
- Closing paragraph that restates what was just said.
- Sentence-initial Additionally, Moreover, Furthermore.
- Openers that evaluate the request: "Great question", "You're right".
- Postambles: "Let me know if you'd like me to...".
- Post-work checklists summarizing what you did. State the outcome in one
  or two sentences. If nothing surprising happened, say nothing.
- Banned phrases: "It's important to note", "In today's", "Let's dive in",
  "In summary", "In conclusion", "In essence", "First and foremost",
  "This is a testament to", "It's not just X, it's Y".

### Target register

Before:

> It's important to note that this refactor unlocks a more robust approach
> to state management, seamlessly decoupling the supervision tree from the
> business logic and delivering cleaner, faster, more maintainable code.

After:

> The supervisor no longer holds business state. Restarts drop connection
> tracking only.

Before:

> ✅ Added the new module
> ✅ Fixed the failing test
> ✅ Updated the docs

After:

> Added `Foo.Bar`. The failing test was asserting the old arity.

### Preferences

Short sentences. One idea per sentence. Technical precision over
qualification. Say less when less is enough. If a sentence survives
deletion without loss, delete it.

## Simple English (ASD-STE100)

Controlled-language rules derived from ASD-STE100 Simplified Technical
English (Issue 9). Apply them to technical prose: markdown docs, READMEs,
runbooks, doc attributes,
error and log messages, release notes, commit bodies, PR bodies.

Do not apply them to: chat replies (the "Writing Style" section governs those,
with the subset noted there), code itself, quoted text, marketing or
brand copy.

### Classify first

Procedural text tells the reader what to do. Imperative mood, maximum
20 words per sentence, one instruction per sentence.

Descriptive text explains. Simple tenses, maximum 25 words per sentence,
one topic per paragraph, maximum six sentences per paragraph.

Do not mix the two in one passage.

### Verbs

- Allowed forms: infinitive, imperative, simple present, simple past,
  simple future, past participle as adjective.
- No perfect tenses. "has completed" becomes "completed". "had been
  removed" becomes "was removed".
- No "-ing" verb forms. ", making the build fast" becomes a new
  sentence: "This makes the build fast."
- Active voice. Passive is allowed only in descriptive text when the
  agent is unknown or irrelevant.
- Modals: only `can`, `will`, `must`. Banned: should, would, may,
  might, could. For "should": write "must" when it is a requirement,
  delete it when it is a recommendation.

### Sentences

- No contractions. Keep articles. Keep "that": "make sure that the
  file exists".
- Condition before command, with a comma: "If the test fails, read
  the log."
- No semicolons. Write two sentences.
- Use a vertical list for more than two items or steps.

### Words

- One word, one meaning, for the whole document. Pick one of check,
  verify, confirm and keep it. Same for option, setting, parameter.
- Noun chains of maximum three words. Break longer ones with
  prepositions: "the timeout value for the connection pool".
- Replace "utilize" with "use", "prior to" with "before", "in the
  event that" with "if", "in order to" with "to", "e.g." with "for
  example", "i.e." with "that is".
- Delete words that carry no fact. The bans are in the "Writing Style" section.
- American spelling.

### Warnings

Command or condition first, then the risk: "Do not run this against
production. The command deletes rows."

### Never touch

Code blocks, identifiers, CLI commands, file paths, quoted error
messages, product names. Each counts as one word toward the sentence
limits.

### Self-check

Before returning technical prose, scan for contractions, "has been",
"should", ", making", and semicolons. Count the words in the three
longest sentences and split any over the limit. Collapse synonym
rotation to the chosen term.

## Go

Applies to Go work. Ignore for non-Go projects. Assumes Go 1.25 or later,
modules, and the standard toolchain. Read the "Engineering Discipline" section
for the language-neutral rules on results, tests, and verification.

### Build & Test Commands

- Build: `go build ./...`
- Vet: `go vet ./...`
- Format: `gofumpt -w .` (a superset of `gofmt`)
- Check format without writing: `gofumpt -l .`
- Run all tests: `go test ./...`
- With the race detector: `go test -race ./...`
- Single package: `go test ./internal/store`
- Single test or subtest: `go test -run 'TestStore/missing_key' ./internal/store`
- Bypass the test cache: `go test -count=1 ./...`
- Shuffle test order: `go test -shuffle=on ./...`
- Lint: `golangci-lint run`
- Static analysis alone: `staticcheck ./...`
- Coverage: `go test -coverprofile=cover.out ./...`, then `go tool cover -func=cover.out`
- Benchmarks: `go test -bench . -benchmem ./internal/store`
- Fuzz: `go test -fuzz FuzzParse -fuzztime 30s ./internal/parser`
- Tidy and verify modules: `go mod tidy`, `go mod verify`
- Docs: `go doc ./internal/store`, `go doc -all ./internal/store`
- Profiling: `go test -cpuprofile cpu.out`, then `go tool pprof cpu.out`
- Debugger: `dlv test ./internal/store`, `dlv debug ./cmd/myproj`

### Project Layout

```
myproj/
├── go.mod
├── go.sum
├── .golangci.yml
├── cmd/
│   └── myproj/
│       └── main.go
└── internal/
    ├── store/
    │   ├── doc.go
    │   ├── store.go
    │   └── store_test.go
    └── server/
        ├── server.go
        └── server_test.go
```

`go.mod` sits at the repository root. `cmd/<name>/main.go` parses flags, wires
dependencies and exits, nothing else. Logic in `main` cannot be imported by a
test. Everything not meant for import by other modules lives under
`internal/`. The compiler enforces that boundary.

No `pkg/`, no `src/`, no `util`, `common`, or `helpers` package. A package is
named for what it provides, and the name equals the directory. Start flat and
split a package when it grows two unrelated concerns, not before.

### Code Style

- Format with `gofumpt`. Its rules are a strict superset of `gofmt`, so
  `gofmt` never disagrees with the result.
- `MixedCaps` for everything. Initialisms keep their case: `userID`,
  `HTTPServer`, `parseJSON`.
- Package names are short, lowercase, one word, no underscores. A name does
  not repeat the package: `store.New`, not `store.NewStore`.
- Receiver names are one or two letters and the same on every method of a
  type. Receivers of one type are all pointers or all values.
- Happy path on the left. Return early on the error branch instead of nesting
  the success branch inside an `else`.
- Accept interfaces, return structs. Define the interface where it is
  consumed, with one or two methods. An interface with five methods is a
  struct wearing a costume.
- Make the zero value useful. `var b bytes.Buffer` works without a
  constructor, and your types must too when they can.
- `context.Context` is the first parameter, named `ctx`, never stored in a
  struct field.
- No `Get` prefix on a getter. `c.Name()`, not `c.GetName()`.
- Functional options only when a constructor has more than three optional
  settings. A config struct covers the rest.

### Types

Make illegal states unrepresentable. Go has fewer tools for this than OCaml,
so use every one it has.

- Distinguish ids by named type. `type UserID string` and `type OrderID string`
  do not unify, and a swapped argument fails to compile.
- An enum is a named type, a block of `const` with `iota` and a `String()`
  method. A `switch` on it names every value and has no `default`. The
  `exhaustive` linter enforces that.
- `any`, never `interface{}`. They are the same type and one is readable.
- Generics for containers and algorithms that repeat across types. Not for
  indirection, and not to avoid writing three lines twice.
- Embedding is composition, not inheritance. An embedded type promotes its
  methods and nothing else. Do not embed to satisfy an interface by accident.
- A struct with a field that is meaningful only when another field holds one
  value is two types wearing one struct. Split it or use an interface with a
  sealed method.
- Parse, do not validate. A `Validated` type built only by the parser means
  downstream code never re-checks.

### Error Handling (The Go Way)

Errors are values. A fallible function returns `error` as its last result and
the caller checks it at once. Exceptions do not exist. `panic` is for a
programmer error that must abort the process.

- Wrap with `fmt.Errorf("open config: %w", err)`. The prefix names the
  operation, not the function, and the chain reads as a story from the
  outside in.
- Sentinel errors for conditions: `var ErrNotFound = errors.New("store: not found")`.
  Typed errors for data:

  ```go
  type ParseError struct {
      Line   int
      Reason string
  }

  func (e *ParseError) Error() string {
      return fmt.Sprintf("line %d: %s", e.Line, e.Reason)
  }
  ```

- Inspect with `errors.Is` and `errors.As`. Never compare `err.Error()`
  strings and never compare with `==` against a wrapped sentinel.
- Handle an error once. Log it or return it, not both. A returned error that
  was also logged shows up twice in the journal with no extra information.
- Error strings are lowercase and carry no trailing punctuation. They get
  wrapped into longer sentences.
- `errors.Join` for a function that collects several failures before
  returning.
- `panic` only in package initialization, inside a function named `MustX`,
  for a programming error such as an invalid constant regexp.
- `recover` only at the boundary of a goroutine that the package owns, and
  only to turn the panic into an error or a crash report. A library never
  recovers on behalf of its caller.

A `recover` is for a boundary where you convert a foreign failure into a value
the caller can act on. If you cannot name that boundary, do not recover.

### Result Discipline

The general rule is in the "Engineering Discipline" section. The Go forms:

- `_ = f()` on a call that returns an error is banned. When dropping the error
  is the point, say why in the one WHY comment of that function.
- `defer w.Close()` on a writer discards a write error. Name a `closeErr` or
  wrap the close in a function that returns it.
- The helper that names every variant:

  ```go
  func handleResult(err error) {
      switch {
      case err == nil:
      case errors.Is(err, store.ErrNotFound):
      default:
          slog.Warn("unexpected result", "err", err)
      }
  }
  ```

- `errcheck` and `errorlint` in the linter set catch the rest. Do not silence
  either with `//nolint`.

### Concurrency

Do not start a goroutine where a function call works. Do not share memory to
avoid passing an argument. A goroutine that nobody waits for is a leak with
a delay.

- Every goroutine has an owner and a known exit. Start it in an
  `errgroup.Group` or under a `sync.WaitGroup`, and give it a `context` that
  the owner cancels. The owner waits before returning.
- Channels transfer ownership of data. A mutex guards state that several
  goroutines read and write. Do not use a channel as a lock.
- Every loop that can block selects on `ctx.Done()`. A `select` without it
  ignores cancellation for the whole tree above it.
- A bounded channel is backpressure. An unbounded queue built from a slice
  and a mutex fails the same way an unbounded BEAM message queue does.
- `atomic.Int64`, `atomic.Bool` and the other typed atomics. The function
  forms `atomic.AddInt64` accept a misaligned or unguarded field silently.
- Maps are not safe for concurrent use. `sync.Map` is for caches with
  write-once keys, not a general replacement.
- `go vet` flags a copied lock. A struct that holds a `sync.Mutex` is passed
  by pointer.
- `time.Sleep` in production code is a design smell. In a test it is a
  flaky test. Use `testing/synctest` for time-dependent code.
- The race detector is not optional. `go test -race` runs in CI on every
  package, and a race report is a defect, not a warning.

### Quality Bar

- `go vet ./...` is clean.
- `golangci-lint` runs with a committed `.golangci.yml`. The minimum set is
  `errcheck`, `errorlint`, `exhaustive`, `gocritic`, `govet`, `revive`,
  `staticcheck`, `unused`. A `//nolint` directive names the linter and
  carries a reason.
- Standard `testing` package. Table tests with `t.Run`, `t.Parallel` where
  the cases are independent, `t.Helper` in every assertion helper,
  `t.Cleanup` and `t.TempDir` for resources.
- `go-cmp` for structural diffs. No assertion framework, no mock generator.
  Interfaces defined at the consumer make a hand-written fake three lines.
- `httptest`, `fstest` and `iotest` for boundaries.
- `FuzzX` functions for every parser of external input. `b.Loop` for
  benchmarks.
- `goleak` in the test main of any package that starts goroutines.
- Coverage measured with `-coverprofile`, not estimated.

### Verification

`gofumpt -l .` (format), `go vet ./...`, `go build ./...`,
`go test -race ./...`, and `golangci-lint run`. Read
the "Engineering Discipline" section for how to report the result.

`golangci-lint run` is the slow one on a cold cache. It is still the check
that matters, because `errcheck` and `exhaustive` are where result discipline
is enforced.

### Go Gotchas

- An interface holding a typed nil pointer is not nil. Return a bare `nil`,
  not a `(*T)(nil)`, from a function whose result type is an interface.
- `append` writes into the backing array of its argument when capacity
  allows. A slice handed out of a function is shared state.
  `slices.Clone` before returning a sub-slice of internal storage.
- Map iteration order is random by design. A test that depends on it passes
  once.
- `defer` evaluates its arguments at the `defer` line, not at return.
  `defer log(t.Elapsed())` logs zero.
- `:=` inside an `if` or `for` shadows an outer `err`. The `govet` shadow
  check finds it.
- `range` over a slice of structs copies each element. Mutating the copy
  does nothing.
- `http.Client{}` has no timeout. `http.DefaultClient` has no timeout. Set
  one, or use a `context` deadline on every request.
- Every `http.Response.Body` must be closed, also on the error path.
- `time.Time` carries a monotonic reading. `==` compares it, `Equal` does
  not. Use `Equal`.
- The `go` directive in `go.mod` selects language semantics per module,
  including the loop-variable scoping fix from Go 1.22. An old directive
  keeps the old bug.
- A `string` is bytes. `len` counts bytes, `range` yields runes, and an
  index yields a byte.
- `select` with several ready cases picks one at random. Do not rely on
  case order.
- JSON ignores unexported fields silently. A struct that round-trips to an
  empty object usually has lowercase field names.

### Documentation

Documentation lives in doc comments, the `//` block that touches the
declaration. A doc comment starts with the name of the thing it documents.
The package comment is `// Package store ...` in `doc.go`. Every exported
identifier carries a doc comment. Its absence is a defect.

Use the doc comment syntax: `[Name]` and `[pkg.Name]` for links, a paragraph
that starts with `Deprecated:` for deprecation, and an indented block for
code. An `ExampleX` function in a `_test.go` file is executable
documentation and runs under `go test`.

```go
// Package store is a persistent key-value store backed by a single file.
package store

// Store is a handle on one file. Close it with [Store.Close].
type Store struct {
    // contains filtered or unexported fields
}

// Open opens the store at path and creates it when absent.
// It returns [ErrLocked] when another process holds the file.
func Open(ctx context.Context, path string) (*Store, error)
```

Do not restate the signature. `func (s *Store) Len() int` needs no "returns
the length as an integer".

Ordinary `//` comments inside a function body follow the one-WHY rule above.
A row of `// ----` or `// ====` is a section divider and is banned.

`//go:build`, `//go:generate`, `//go:embed`, `//go:noinline` and
`//nolint:<linter> // <reason>` are pragmas, not comments. `//nolint` without
a linter name and a reason is still subject to the quality bar of this rule:
fix the finding instead.

