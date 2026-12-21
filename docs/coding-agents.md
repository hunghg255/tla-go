# Coding agents

A coding agent (Claude Code, Codex, Cursor, Copilot...) can write a model,
run `tla-go`, read the violation, and report it to you before it edits
anything. This page gives the prompts, the skill files, and what the agent
has to read in the output.

## What the agent reads

- [`docs/llms.txt`](llms.txt): the whole tool on one page, written for
  language models. Point the agent at it first.
- [`skills/tla-go/SKILL.md`](../skills/tla-go/SKILL.md): a skill that
  models Go code and checks it. Copy the `skills/tla-go` folder into your
  agent's skills folder (for Claude Code: `.claude/skills/tla-go/`).
- [`skills/finding-bugs/SKILL.md`](../skills/finding-bugs/SKILL.md): the
  bug-scanning method of [Finding bugs](finding-bugs.md) as a skill.

## The prompts

### Verify a piece of code

```text
Read https://raw.githubusercontent.com/hunghg255/tla-go/HEAD/docs/llms.txt, then use tla-go to
formally verify <the code: a package, a file, a feature>. Model the state, the operations and the
points where another call can interleave (tla.Yield), write the rules the code promises as
exported func() bool, and run tla-go. Show me each violation with its steps and the "Replay it"
line, say whether you think the bug is in the code or in the rule, and ask before you change any
code. Never weaken a rule, narrow the inputs or add a constraint to make a run pass.
```

The prompt has four instructions:

1. Read `llms.txt`, so the agent learns the tool from its documentation and
   not from memory.
2. Model the interleavings explicitly, so races are in the search.
3. Report each violation with its steps, so you see the trace and not a
   summary.
4. Ask before changing code, so you decide whether the bug is in the code
   or in the property.

### Find a race

```text
Use tla-go (docs: https://raw.githubusercontent.com/hunghg255/tla-go/HEAD/docs/llms.txt) to look
for races in <file or type>. Write a model where each exported method that touches shared state is
an action, put tla.Yield() wherever the real code does I/O or releases a lock, cap requests with
//tla:max_calls 2, and write the invariant the code relies on. Run tla-go with --check-deadlock.
Report every violation with its trace and Replay it line; then propose the smallest fix, show that
the same --replay schedule passes, and ask before applying it to the real code.
```

### Scan a folder for bugs

```text
Scan <folder> for bugs with tla-go. Follow docs/finding-bugs.md in the tla-go repo exactly
(https://raw.githubusercontent.com/hunghg255/tla-go/HEAD/docs/finding-bugs.md): list every
function, apply every property that fits, use the template and inputs, prove the setup can fail
every 10 functions, and report only violations that meet all six conditions. Never change the code
under check. Write results to findings/<name>.md: the counts, one entry per bug in the write-up
format, the rejected list, and anything you could not check with the reason.
```

### Bằng tiếng Việt

```text
Đọc https://raw.githubusercontent.com/hunghg255/tla-go/HEAD/docs/llms.txt, sau đó dùng tla-go để
kiểm chứng hình thức <phần code: package, file hoặc tính năng>. Mô hình hoá state, các thao tác và
những điểm mà lời gọi khác có thể chen vào (tla.Yield), viết các quy tắc mà code cam kết thành hàm
exported func() bool, rồi chạy tla-go. Với mỗi vi phạm, cho tôi xem từng bước và dòng "Replay it",
nói bạn nghĩ lỗi nằm ở code hay ở quy tắc, và hỏi tôi trước khi sửa code. Không bao giờ nới lỏng
quy tắc, thu hẹp input hay thêm constraint chỉ để cho lần chạy pass.
```

## What the agent should report

A useful report has what the output carries:

- **The rule that broke**: `Error: Invariant NoOverdraft is violated.`
  names the function.
- **The steps**: each `State n: <...>` header names the call that ran (with
  its arguments, its task, and `resumes` for a call carried on after a
  pause), and the lines under it give every variable after the call. Lines
  in parentheses list the calls in flight.
- **The schedule**: the `Replay it:` line reruns exactly those steps. The
  agent uses it to confirm a fix.
- **The replay verdict**: `Replayed on the compiled Go code: it reaches the
  same states.` means the trace is real Go behaviour, not an interpreter
  artefact.
- **The exit status**: 0 pass, 12 a rule broke or a crash, 13 a property
  about the future, 11 deadlock, 2 incomplete search, 3 unsupported Go,
  4 a tla-go bug. The agent can tell a pass from a failure without parsing
  text.

## Rules for the agent

- Read the code and its tests first. Every action, rule and bound in the
  model should be traceable to the code or its documentation.
- Never weaken a rule, narrow an input or add a constraint to make a run
  pass. Change a rule only when the requirements justify it, and say so.
- Add `//tla:fair` only where the real system guarantees the call
  (a retry loop, a scheduler), never for a user action.
- A `//tla:constraint` limits the search; say what each one leaves out.
- Keep the state finite: bounds on inputs don't bound what actions
  compute. Cap counters, or use `//tla:max_calls`.
- An unfinished search (exit 2), unsupported Go (exit 3) or a parse error
  is not a pass.
- Break each rule once on purpose and see it fail before trusting a pass.
- Report what was checked: files, rules, bounds (`--int-range`,
  `--strings`, `--max-len`, `--max-tasks`), assumptions, and the state
  counts.
