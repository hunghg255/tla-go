# Coding agent

Một coding agent (Claude Code, Codex, Cursor, Copilot...) có thể viết model, chạy
`tla-go`, đọc vi phạm và báo cho bạn trước khi sửa bất cứ thứ gì. Trang này có sẵn
prompt, file skill, và những gì agent phải đọc trong output.

## Agent đọc gì

- [`docs/llms.txt`](../llms.txt): toàn bộ công cụ trên một trang, viết cho mô hình ngôn
  ngữ. Hãy trỏ agent tới đây trước.
- [`skills/tla-go/SKILL.md`](../../skills/tla-go/SKILL.md): skill mô hình hoá code Go và
  kiểm nó. Copy thư mục `skills/tla-go` vào thư mục skill của agent (với Claude Code:
  `.claude/skills/tla-go/`).
- [`skills/finding-bugs/SKILL.md`](../../skills/finding-bugs/SKILL.md): phương pháp quét
  bug ở trang [Tìm bug](finding-bugs.md) dưới dạng skill.

## Các prompt

### Kiểm chứng một đoạn code

```text
Read https://raw.githubusercontent.com/hunghg255/tla-go/HEAD/docs/llms.txt, then use tla-go to
formally verify <the code: a package, a file, a feature>. Model the state, the operations and the
points where another call can interleave (tla.Yield), write the rules the code promises as
exported func() bool, and run tla-go. Show me each violation with its steps and the "Replay it"
line, say whether you think the bug is in the code or in the rule, and ask before you change any
code. Never weaken a rule, narrow the inputs or add a constraint to make a run pass.
```

Prompt có bốn chỉ dẫn:

1. Đọc `llms.txt`, để agent học công cụ từ tài liệu chứ không từ trí nhớ.
2. Mô hình hoá rõ các điểm đan xen, để race nằm trong phạm vi tìm kiếm.
3. Báo mỗi vi phạm kèm các bước, để bạn thấy trace chứ không phải bản tóm tắt.
4. Hỏi trước khi đổi code, để bạn quyết định bug nằm ở code hay ở tính chất.

### Tìm race

```text
Use tla-go (docs: https://raw.githubusercontent.com/hunghg255/tla-go/HEAD/docs/llms.txt) to look
for races in <file or type>. Write a model where each exported method that touches shared state is
an action, put tla.Yield() wherever the real code does I/O or releases a lock, cap requests with
//tla:max_calls 2, and write the invariant the code relies on. Run tla-go with --check-deadlock.
Report every violation with its trace and Replay it line; then propose the smallest fix, show that
the same --replay schedule passes, and ask before applying it to the real code.
```

### Quét một thư mục để tìm bug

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

## Agent nên báo cáo gì

Một báo cáo hữu ích có những gì output mang theo:

- **Quy tắc bị phá**: `Error: Invariant NoOverdraft is violated.` nêu tên hàm.
- **Các bước**: mỗi tiêu đề `State n: <...>` nêu lời gọi đã chạy (cùng tham số, task,
  và `resumes` cho lời gọi chạy tiếp sau khi dừng), và các dòng bên dưới cho giá trị
  mọi biến sau lời gọi. Các dòng trong ngoặc đơn liệt kê lời gọi đang dở.
- **Lịch chạy**: dòng `Replay it:` chạy lại đúng các bước đó. Agent dùng nó để xác
  nhận bản sửa.
- **Kết luận của replay**: `Replayed on the compiled Go code: it reaches the
  same states.` nghĩa là trace là hành vi Go thật, không phải do trình thông dịch
  sinh ra.
- **Exit code**: 0 qua, 12 một quy tắc bị phá hoặc crash, 13 một tính chất về tương
  lai, 11 deadlock, 2 tìm chưa hết, 3 Go không được hỗ trợ, 4 bug của tla-go. Agent
  phân biệt được qua hay thất bại mà không cần phân tích văn bản.

## Quy tắc cho agent

- Đọc code và test của nó trước. Mọi action, quy tắc và giới hạn trong model phải
  truy ngược được về code hoặc tài liệu.
- Không bao giờ nới lỏng quy tắc, thu hẹp input hay thêm constraint chỉ để lần chạy
  qua. Chỉ đổi quy tắc khi yêu cầu cho phép, và nói rõ điều đó.
- Chỉ thêm `//tla:fair` ở nơi hệ thống thật bảo đảm có lời gọi (vòng lặp retry,
  scheduler), không bao giờ cho hành động của người dùng.
- `//tla:constraint` giới hạn phép tìm kiếm; hãy nói mỗi cái bỏ qua điều gì.
- Giữ số trạng thái hữu hạn: giới hạn input không giới hạn được những gì action tính
  ra. Hãy chặn trên bộ đếm, hoặc dùng `//tla:max_calls`.
- Tìm chưa hết (exit 2), Go không được hỗ trợ (exit 3) hay lỗi cú pháp đều không phải
  là qua.
- Cố tình phá mỗi quy tắc một lần và thấy nó thất bại rồi mới tin kết quả qua.
- Báo lại những gì đã kiểm: file, quy tắc, giới hạn (`--int-range`, `--strings`,
  `--max-len`, `--max-tasks`), giả định, và số trạng thái.
