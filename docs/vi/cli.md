# Tham khảo CLI

Mọi cách chạy `tla-go`, mọi tuỳ chọn, và ý nghĩa của từng exit code.

```bash
tla-go [options] model.go [more.go | dir ...]
tla-go [TLC options] Spec.tla
tla-go --explain model.go [...]
```

| Dạng | Việc nó làm |
| --- | --- |
| `tla-go model.go` | Kiểm model Go bằng engine gốc; chạy lại mọi phản ví dụ trên code đã biên dịch |
| `tla-go --engine tlc model.go` | Dịch model sang TLA+, kiểm bằng TLC, rồi đối chiếu kết luận của TLC với engine gốc |
| `tla-go Spec.tla` | Kiểm một spec TLA+ thuần với `Spec.cfg` nằm cạnh nó, như TLC |
| `tla-go --explain model.go` | In ra, dưới dạng JSON, những gì được kiểm và vì sao; không kiểm |

Tên kết thúc bằng `.go`, hoặc một thư mục, là model Go (một thư mục là một
package: mọi file `.go` không phải test trong đó). Tên khác là spec TLA+. Glob
đặt trong nháy như `'models/*.go'` mở rộng thành mọi file khớp, theo thứ tự sắp
xếp, và mỗi file được kiểm như một model riêng. Tuỳ chọn có thể đứng trước hoặc
sau tên file.

Khi có nhiều file, tla-go in `Checking <file>` trước mỗi file và thoát với mã
đầu tiên khác 0.

## Tuỳ chọn cho model Go

| Tuỳ chọn | Ý nghĩa |
| --- | --- |
| `--max-states N` | Dừng sau N trạng thái khác nhau (mặc định 1.000.000; exit 2: tìm chưa hết) |
| `--max-tasks N` | Số lời gọi action đang dở cùng lúc, dừng ở `tla.Yield`, mutex hay channel (mặc định 2); không đếm goroutine |
| `--check-deadlock` | Thất bại ở trạng thái mà không action nào thay đổi được gì (exit 11) |
| `--strict-panics`, `--crashes` | Thất bại cả khi model tự panic, không chỉ với lỗi runtime của Go |
| `--expect ErrX` | Với `--strict-panics`, panic mang biến lỗi `ErrX` (`errors.Is`) sẽ từ chối lời gọi; lặp lại để thêm |
| `--int-range A..B` | Các int được thử cho tham số int và biến `//tla:any` (mặc định -3..3) |
| `--strings a,b,...` | Các string được thử (mặc định `""`, `a`, `b`) |
| `--max-len N` | Slice dài nhất, và số key nhiều nhất của map, được thử (mặc định 2) |
| `--clock-step D` | Với model có đọc đồng hồ (`time.Now`, `Since`, `Until`, `Sleep`): một bước "time passes" đẩy đồng hồ đi bao xa (duration của Go, mặc định `1s`); xem [Thời gian logic](time.md) |
| `--max-clock-steps N` | Thời gian được trôi bao nhiêu lần trong một chuỗi hành vi (mặc định 3; 0: không bao giờ) |
| `--fair-clock` | Thời gian trôi là weakly fair: với các tính chất, chuỗi hành vi không dừng khi thời gian còn trôi được |
| `--engine native\|tlc` | `native` (mặc định) chạy model Go trong trình thông dịch của tla-go; `tlc` dịch nó sang TLA+, kiểm bằng TLC rồi đối chiếu với `native` |
| `--no-cross-check` | Với `--engine tlc`, in output và kết luận của TLC mà không chạy engine gốc |
| `--replay SCHEDULE` | Chạy một lịch (dòng `Replay it:` của một vi phạm) thay vì tìm kiếm; xem [Tính đồng thời](concurrency.md#run-one-schedule---replay). Bước có chọn giữa các case `select` hay timer sẵn sàng kết thúc bằng `choosing N...` ([Channel](channels.md#schedules)) |
| `--no-replay` | Không chạy phản ví dụ trên code Go đã biên dịch |
| `--emit-tla DIR` | Ghi module TLA+ và cấu hình của nó (`TlaGoModel.tla`, `TlaGoModel.cfg`) vào DIR |
| `--frame` | In dàn ý TLA+ của model (biến, trạng thái đầu, action cùng tập tham số, quy tắc) trước khi kiểm |
| `--explain` | In ra, dưới dạng JSON, hàm nào là action, quy tắc hay tính chất, và vì sao có thứ bị bỏ qua |
| `-h`, `--help` | Hiện cách dùng |

### `--frame`

```text
$ tla-go --frame examples/bank/bank.go
---- MODULE Frame ----
VARIABLES balances, tasks
Init ==
  /\ balances = (("alice" :> 2) @@ ("bob" :> 2))
  /\ tasks = <<>>

Next ==
  \/ \E args \in {<<"alice", "alice", (-3)>>, ...} : Transfer_Start(args)
  \/ \E args \in {...} : Transfer_Resume(args)

Spec == Init /\ [][Next]_vars

====
SPECIFICATION Spec
INVARIANTS
  NoOverdraft
CHECK_DEADLOCK FALSE
```

Đây là dàn ý để đọc, không phải module mà TLC kiểm: `--emit-tla DIR` mới ghi ra
module đó. Model mà bộ dịch không nhận sẽ in cảnh báo và vẫn được kiểm bằng
engine gốc.

## Tuỳ chọn của TLC

Mọi tuỳ chọn của TLC đều được chuyển thẳng khi kiểm một spec TLA+, đúng như TLC
nhận. Model Go chỉ nhận chúng khi có `--engine tlc`, và chỉ những cái mà tla-go
vẫn đọc được kết luận của TLC để đối chiếu:

| Tuỳ chọn | Model Go với `--engine tlc` |
| --- | --- |
| `-workers N\|auto`, `-maxSetSize N`, `-lncheck`, `-fp`, `-fpbits`, `-fpmem`, `-checkpoint`, `-dump`, `-dumpTrace`, `-userFile`, `-seed`, `-aril`, `-depth`, `-deadlock`, `-cleanup`, `-gzip`, `-terse`, `-nowarning` | Chuyển tiếp |
| `-config` | Từ chối: tla-go tự viết cấu hình |
| `-continue` | Từ chối: tla-go dừng ở quy tắc bị phá đầu tiên để chạy lại nó |
| `-inv`, `-invlevel`, `-postCondition` | Từ chối: hãy viết quy tắc bằng một hàm Go |
| `-simulate`, `-generate`, `-dfid` | Từ chối: việc đối chiếu cần một phép tìm kiếm theo chiều rộng đầy đủ |
| `-difftrace`, `-view`, `-tool` | Từ chối: tla-go đọc trạng thái đầy đủ của TLC |
| `-metadir`, `-recover`, `-coverage`, `-debugger`, `-generateSpecTE`, `-teSpecOutDir`, `-loadTrace`, `-messagesAsErrors`, `-suppressMessages` | Từ chối |

Nếu vẫn muốn dùng một tuỳ chọn bị từ chối, hãy ghi bản dịch ra bằng
`--emit-tla DIR` rồi kiểm `DIR/TlaGoModel.tla` như một spec.

## Biến môi trường

| Biến | Ý nghĩa |
| --- | --- |
| `TLA2TOOLS_JAR` | Dùng file jar TLC này thay vì tải bản đã ghim |
| `TLA_GO_CACHE_DIR` | Nơi giữ file jar TLC đã tải (mặc định: thư mục cache của người dùng, `tla-go`) |
| `TLA_GO_TLC_TESTS` | `1` làm `go test` tải TLC và đối chiếu mọi model |

TLC là bản v1.8.0 (`tla2tools.jar`, có kiểm SHA-256) và cần Java 11 trở lên trong
`PATH`. Engine gốc và replay không cần Java hay TLC; replay cần lệnh `go`.

## Exit code

| Mã | Ý nghĩa |
| --- | --- |
| 0 | Không quy tắc nào bị phá |
| 1 | Dòng lệnh sai, hoặc một tuỳ chọn TLC không áp dụng cho model Go |
| 2 | Dừng ở `--max-states`; tìm chưa hết |
| 3 | Model dùng phần Go mà tla-go không chạy được (hoặc không dịch được, với `--engine tlc`), hoặc không có gì để kiểm: không có action và quy tắc nào |
| 4 | Kết luận của TLC khác engine gốc, hoặc code đã biên dịch không đi theo trace: bug của tla-go |
| 5 | Không chạy được TLC (thiếu Java, thiếu jar) |
| 11 | Gặp deadlock (`--check-deadlock`) |
| 12 | Một quy tắc hay quy tắc `//tla:always` bị phá, hoặc một lời gọi crash (lỗi runtime của Go; mọi panic với `--strict-panics`) |
| 13 | Một tính chất về tương lai bị phá |

Khi phép kiểm qua, mỗi action chưa từng đổi trạng thái được nêu tên trong một
dòng `Warning:`. Exit code vẫn là 0.

Spec TLA+ thoát với mã của chính TLC (10 assumption, 11 deadlock, 12 safety, 13
liveness, 14 `Assert`, 75-77 lỗi tính toán, 150-151 lỗi cú pháp, 255 khác).
